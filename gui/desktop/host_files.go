package desktop

import "vibevalley.dev/vibevalley/gui/host/platform"

// PickFile opens the native single-file chooser dialog and returns the selected path.
func (s *Shell) PickFile(title string) (string, bool) {
	if title == "" {
		title = "Select File"
	}
	paths, err := platform.PickFiles(title, false)
	if err != nil || len(paths) == 0 || paths[0] == "" {
		return "", false
	}
	return paths[0], true
}

// OpenLocalPath opens a local file path via OnOpenFile or the system editor when running natively.
func (s *Shell) OpenLocalPath(path string) error {
	if path == "" {
		return nil
	}
	if s.OnOpenFile != nil {
		s.OnOpenFile(path, 0)
		return nil
	}
	if platform.IsAppRunning() {
		return platform.OpenInEditor("", path, 0)
	}
	return nil
}

// SaveExportFile opens the native save-file dialog for an exported artifact.
func (s *Shell) SaveExportFile(srcPath, defaultName string) (string, error) {
	defaultPath := srcPath
	if defaultPath == "" {
		defaultPath = defaultName
	}
	return platform.SaveFileDialog("Save File", defaultPath)
}
