// Command server is a service of the tests on a real Docker: it says which build
// it is, and runs until it is stopped. With an argument, it is a job.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

var build = "none"

func main() {
	stopSignals := make(chan os.Signal, 1)
	signal.Notify(stopSignals, syscall.SIGTERM)
	fmt.Println("build", build)

	isJob := len(os.Args) > 1
	if !isJob {
		<-stopSignals
	}
}
