package viz

import (
	"embed"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os/exec"
	"runtime"

	"github.com/bluebricks-co/briccolo/pkg/graph/sqlite"
)

//go:embed ui
var uiFiles embed.FS

// Serve starts an HTTP server on a random local port, opens the browser, and
// blocks until the process is killed.
func Serve(store *sqlite.Store) error {
	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		return fmt.Errorf("embed ui: %w", err)
	}

	mux := http.NewServeMux()
	mux.Handle("/api/graph", GraphHandler(store))
	mux.Handle("/", http.FileServer(http.FS(ui)))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	addr := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	fmt.Printf("Serving graph at %s\n", addr)
	openBrowser(addr)

	return http.Serve(ln, mux)
}

func openBrowser(url string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
		args = []string{url}
	case "windows":
		cmd = "cmd"
		args = []string{"/c", "start", url}
	default:
		cmd = "xdg-open"
		args = []string{url}
	}
	_ = exec.Command(cmd, args...).Start()
}
