package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

const (
	defaultLogRetentionDays = 7
	maxLogRetentionDays     = 365
	appLogMaxBytes          = 16 << 20 // 16 MB safety cap before same-day rotation
	launcherLogMaxBytes     = 8 << 20  // 8 MB safety cap for appdeck.log / imports.log
)

var (
	appLogRetentionDaysCache      atomic.Int64
	launcherLogRetentionDaysCache atomic.Int64
)

func init() {
	appLogRetentionDaysCache.Store(defaultLogRetentionDays)
	launcherLogRetentionDaysCache.Store(defaultLogRetentionDays)
}

func resolveLogRetention(appDays, launcherDays *int) {
	a := defaultLogRetentionDays
	if appDays != nil && *appDays >= 0 && *appDays <= maxLogRetentionDays {
		a = *appDays
	}
	l := defaultLogRetentionDays
	if launcherDays != nil && *launcherDays >= 0 && *launcherDays <= maxLogRetentionDays {
		l = *launcherDays
	}
	appLogRetentionDaysCache.Store(int64(a))
	launcherLogRetentionDaysCache.Store(int64(l))
}

func nextArchivePath(archiveDir, dateStr, ext string) string {
	base := filepath.Join(archiveDir, dateStr+ext)
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; ; i++ {
		cand := filepath.Join(archiveDir, fmt.Sprintf("%s.%d%s", dateStr, i, ext))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}

// rotateFileIfNeeded moves activePath into archiveDir/YYYY-MM-DD.log when the
// file is from a previous calendar day or exceeds maxBytes.
func rotateFileIfNeeded(activePath, archiveDir string, maxBytes int64, now time.Time) {
	info, err := os.Stat(activePath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return
	}
	modDate := info.ModTime().In(now.Location()).Format("2006-01-02")
	today := now.Format("2006-01-02")
	if modDate == today && (maxBytes <= 0 || info.Size() <= maxBytes) {
		return
	}
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return
	}
	_ = os.Rename(activePath, nextArchivePath(archiveDir, modDate, ".log"))
	// Rotate sibling .err (Windows elevated stderr) alongside the main log.
	errPath := activePath + ".err"
	if errInfo, err := os.Stat(errPath); err == nil && !errInfo.IsDir() && errInfo.Size() > 0 {
		_ = os.Rename(errPath, nextArchivePath(archiveDir, modDate, ".err"))
	}
}

// pruneArchiveDir deletes rotated log files older than keepDays (0 = keep forever).
// Active files (current.log, current.log.err) are never deleted here.
func pruneArchiveDir(archiveDir string, keepDays int, now time.Time) {
	if keepDays <= 0 {
		return
	}
	entries, err := os.ReadDir(archiveDir)
	if err != nil {
		return
	}
	cutoffTime := now.AddDate(0, 0, -keepDays)
	cutoffDate := cutoffTime.In(now.Location()).Format("2006-01-02")
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == "current.log" || name == "current.log.err" {
			continue
		}
		if len(name) >= 10 {
			if _, perr := time.Parse("2006-01-02", name[:10]); perr == nil {
				if name[:10] <= cutoffDate {
					_ = os.Remove(filepath.Join(archiveDir, name))
				}
				continue
			}
		}
		if info, ierr := e.Info(); ierr == nil && info.ModTime().Before(cutoffTime) {
			_ = os.Remove(filepath.Join(archiveDir, name))
		}
	}
}

// rotateLauncherLogOnBoot ensures logs/appdeck/ exists, migrates any legacy
// logs/appdeck.log, rotates current.log when from a previous day or past 8 MB,
// and prunes archives older than keepDays.
// Called at startup before os.Stdout/os.Stderr are redirected to the file.
func rotateLauncherLogOnBoot(logDir string, keepDays int, now time.Time) {
	archiveDir := filepath.Join(logDir, "appdeck")
	_ = os.MkdirAll(archiveDir, 0o755)
	active := filepath.Join(archiveDir, "current.log")
	legacy := filepath.Join(logDir, "appdeck.log")
	if info, err := os.Stat(legacy); err == nil && !info.IsDir() {
		modDate := info.ModTime().In(now.Location()).Format("2006-01-02")
		_ = os.Rename(legacy, nextArchivePath(archiveDir, modDate, ".log"))
	}
	rotateFileIfNeeded(active, archiveDir, launcherLogMaxBytes, now)
	pruneArchiveDir(archiveDir, keepDays, now)
	// Clean up legacy .old file from older launcher versions.
	if keepDays > 0 {
		oldPath := filepath.Join(logDir, "appdeck.log.old")
		if info, err := os.Stat(oldPath); err == nil && info.ModTime().Before(now.AddDate(0, 0, -keepDays)) {
			_ = os.Remove(oldPath)
		}
	}
}

// prepareAppLog ensures logs/<id>/ exists, migrates any legacy logs/<id>.log,
// rotates current.log if it is from a previous day or over appLogMaxBytes,
// and prunes expired archives.
func (s *Server) prepareAppLog(a *App) {
	if s.cfg.LogDir == "" || a == nil {
		return
	}
	now := time.Now()
	appDir := filepath.Dir(s.logPath(a))
	_ = os.MkdirAll(appDir, 0o755)
	legacy := filepath.Join(s.cfg.LogDir, a.ID+".log")
	if info, err := os.Stat(legacy); err == nil && !info.IsDir() {
		modDate := info.ModTime().In(now.Location()).Format("2006-01-02")
		_ = os.Rename(legacy, nextArchivePath(appDir, modDate, ".log"))
	}
	rotateFileIfNeeded(s.logPath(a), appDir, appLogMaxBytes, now)
	pruneArchiveDir(appDir, int(appLogRetentionDaysCache.Load()), now)
}

func (s *Server) isAppRunning(id string) bool {
	if s.cfg.StateFile == "" {
		return false
	}
	pid := loadState(s.cfg.StateFile)[id].PID
	return pid != 0 && pidAlive(pid)
}

func (s *Server) startLogPruner() {
	if s.cfg.LogDir == "" {
		return
	}
	s.pruneAllLogs(time.Now())
	go func() {
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for range t.C {
			s.pruneAllLogs(time.Now())
		}
	}()
}

// pruneAllLogs rotates idle/closed logs and deletes expired archives according
// to the configured app and launcher retention policies.
func (s *Server) pruneAllLogs(now time.Time) {
	if s.cfg.LogDir == "" {
		return
	}
	launcherDays := int(launcherLogRetentionDaysCache.Load())
	appDays := int(appLogRetentionDaysCache.Load())

	// appdeck.log stays open for os.Stdout/Stderr in GUI mode, so only prune
	// already-rotated archives (and legacy .old) at runtime.
	pruneArchiveDir(filepath.Join(s.cfg.LogDir, "appdeck"), launcherDays, now)
	if launcherDays > 0 {
		oldPath := filepath.Join(s.cfg.LogDir, "appdeck.log.old")
		if info, err := os.Stat(oldPath); err == nil && info.ModTime().Before(now.AddDate(0, 0, -launcherDays)) {
			_ = os.Remove(oldPath)
		}
	}

	// imports.log is opened and closed per import, so it can rotate safely.
	importsActive := filepath.Join(s.cfg.LogDir, importsLogName)
	importsArchive := filepath.Join(s.cfg.LogDir, "imports")
	rotateFileIfNeeded(importsActive, importsArchive, launcherLogMaxBytes, now)
	pruneArchiveDir(importsArchive, launcherDays, now)

	entries, err := os.ReadDir(s.cfg.LogDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == "appdeck" || name == "imports" || name == "appdeck.log" || name == "appdeck.log.old" || name == importsLogName {
			continue
		}
		full := filepath.Join(s.cfg.LogDir, name)
		if e.IsDir() {
			if !s.isAppRunning(name) {
				rotateFileIfNeeded(filepath.Join(full, "current.log"), full, appLogMaxBytes, now)
			}
			pruneArchiveDir(full, appDays, now)
			continue
		}
		// Legacy top-level <id>.log file.
		if strings.HasSuffix(name, ".log") {
			id := strings.TrimSuffix(name, ".log")
			if !s.isAppRunning(id) {
				appDir := filepath.Join(s.cfg.LogDir, id)
				if info, ierr := e.Info(); ierr == nil {
					modDate := info.ModTime().In(now.Location()).Format("2006-01-02")
					if os.MkdirAll(appDir, 0o755) == nil {
						_ = os.Rename(full, nextArchivePath(appDir, modDate, ".log"))
					}
				}
				pruneArchiveDir(appDir, appDays, now)
			}
		}
	}
}

// latestArchivedLog returns the most recent rotated YYYY-MM-DD*.log in appDir.
func latestArchivedLog(appDir string) string {
	entries, err := os.ReadDir(appDir)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		n := e.Name()
		if n == "current.log" || n == "current.log.err" || !strings.HasSuffix(n, ".log") {
			continue
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return filepath.Join(appDir, names[len(names)-1])
}
