// Command gill replaces the real gill in the tests of a Swarm. It only has the
// command gill node.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/installer/node"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != contract.NodeCommand {
		fmt.Fprintln(os.Stderr, "this gill only has the command node")
		os.Exit(2)
	}
	if err := node.RunNodeCommand(context.Background(), os.Args[2:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
