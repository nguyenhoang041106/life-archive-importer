// Life Archive Importer turns the export files of chat services into dated,
// linked markdown notes. It works offline and never changes an export.
package main

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func main() {
	port := flag.Int("port", 0, "port to use on this computer (0 picks a free one)")
	quiet := flag.Bool("no-window", false, "do not open a window")
	data := flag.String("data", "", "folder for settings, output and backups (usually the program's own folder)")
	flag.Parse()

	base, other := *data, ""
	if base == "" {
		base, other = places()
	}
	app, err := NewApp(base, other)
	if err != nil {
		fail("The app could not start: " + err.Error())
	}
	// 127.0.0.1 can only be reached from this computer.
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fail("The app could not start: " + err.Error())
	}
	host := l.Addr().String()
	address := "http://" + host + "/"
	server := NewServer(host, app)
	// The normal build has no black window, so these lines show only in the
	// build with messages.
	fmt.Println("Life Archive Importer " + version + " is running. It works offline.")
	fmt.Println("Settings and output: " + app.base)
	fmt.Println()
	fmt.Println("If no window opens, open this address in your browser:")
	fmt.Println("   " + address)
	fmt.Println()
	if !*quiet {
		fmt.Println("The app stops by itself after you close its window.")
		server.StopWhenUnused(5*time.Minute, 15*time.Second, func() {
			app.mu.Lock() // an import that is running gets to its end
			os.Exit(0)
		})
		go func() {
			if err := showWindow(address); err != nil {
				fmt.Println("No window could be opened: " + err.Error())
			}
		}()
	}
	fail(http.Serve(l, server).Error())
}

func fail(why string) {
	fmt.Println(why)
	fmt.Println("Press Enter to close.")
	fmt.Scanln()
	os.Exit(1)
}

// places gives the program's own folder, and one to use when that cannot be
// written. A program started from inside a ZIP runs in a temporary folder,
// where its output would get lost, so then only the second is used.
func places() (base, other string) {
	if home, err := os.UserHomeDir(); err == nil {
		other = filepath.Join(home, "Documents", "Life Archive Importer")
	}
	exe, err := os.Executable()
	if err != nil {
		return other, ""
	}
	return choose(filepath.Dir(exe), os.TempDir(), other)
}

func choose(own, temp, other string) (string, string) {
	if inside(strings.ToLower(temp), strings.ToLower(own)) && other != "" {
		return other, ""
	}
	return own, other
}

// showFolder opens a folder, the folder of a ZIP with the ZIP picked, or the
// guide in the browser.
func showFolder(p string) error {
	if _, err := os.Stat(p); err != nil {
		return fmt.Errorf("%s is not there any more", p)
	}
	if runtime.GOOS != "windows" {
		return exec.Command("xdg-open", filepath.Dir(p)).Start()
	}
	if strings.HasSuffix(p, ".zip") {
		return exec.Command("explorer.exe", "/select,", p).Start()
	}
	return exec.Command("explorer.exe", p).Start()
}
