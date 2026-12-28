// Command installer is the installer that the suite of the drivers runs. The file
// /mode of its image selects what it does: succeed, fail, sleep or read.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

func main() {
	mode, err := os.ReadFile("/mode")
	if err != nil {
		panic(err)
	}
	switch string(mode) {
	case "succeed":
		fmt.Println("installing")
		writeOutput("url", "postgres://db")
	case "fail":
		writeOutput("partial", "half")
		os.Exit(1)
	case "sleep":
		terminated := make(chan os.Signal, 1)
		signal.Notify(terminated, syscall.SIGTERM)
		fmt.Println("waiting")
		<-terminated
		time.Sleep(200 * time.Millisecond)
		writeOutput("partial", "half")
		fmt.Println("stopped")
		os.Exit(143)
	case "read":
		if _, err := os.ReadFile("/cnab/bundle.json"); err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
	}
}

func writeOutput(name string, value string) {
	const outputsPath = "/cnab/app/outputs"
	if err := os.MkdirAll(outputsPath, 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(outputsPath, name), []byte(value), 0o600); err != nil {
		panic(err)
	}
}
