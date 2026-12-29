//go:build !windows

package webview

const (
	Class      = "LaqtaWindow"
	PanelClass = "LaqtaPanel"
)

func Open(url, dataDir string) error { return nil }

func OpenPanel(url, dataDir string, debug bool) error { return nil }
