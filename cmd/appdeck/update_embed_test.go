//go:build embed

package main

import (
	"testing"
)

// Embedded builds accept a folder-mode release zip and switch the install to
// folder mode, keeping the deck via materializeFolderDeck. The switch hinges
// on detecting the folder-runtime marker in the zip; installLauncherUpdate
// itself swaps os.Executable() and cannot run under test. Pin the detection
// here — the deck-keeping half lives in TestMaterializeFolderDeck, and the
// companion install in TestUpdateAcceptsFolderModeRelease.
func TestEmbeddedUpdateZipModeDetection(t *testing.T) {
	machO := nativeExeBytes()
	folderMode := buildZipBytes(t, map[string][]byte{
		"AppDeck.app/Contents/MacOS/AppDeck":    machO,
		"AppDeck.app/Contents/MacOS/index.html": []byte("<html>dashboard</html>"),
		"AppDeck.app/Contents/MacOS/apps.json":  []byte(`{"apps":[]}`),
	})
	if !zipHasFolderRuntime(folderMode) {
		t.Error("folder-mode release zip not detected as carrying folder runtime")
	}
	allInOne := buildZipBytes(t, map[string][]byte{"appdeck-allinone-darwin-arm64": machO})
	if zipHasFolderRuntime(allInOne) {
		t.Error("bare all-in-one zip misdetected as folder-mode")
	}
	if _, _, err := launcherExecutableFromZip(zipReader(t, folderMode)); err != nil {
		t.Errorf("folder-mode zip holds no pickable launcher executable: %v", err)
	}
}

// The embed build packs its apps inside, so it lives on the aio- release
// line and the update channel must default to aio- tags for it.
func TestEmbeddedRunningFlavor(t *testing.T) {
	if runningFlavor() != "aio" {
		t.Fatalf("runningFlavor() = %q, want aio for the embed build", runningFlavor())
	}
}
