// Command installer stands for gill in the tests on a real Docker: it says what
// it is given, and writes the output that a database has.
package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

func main() {
	// nemo hides the value of an output in what is printed: the URL is not printed
	// whole.
	databaseAddress := strings.TrimPrefix(os.Getenv("DATABASE_URL"), "postgres://")
	databaseHost, databasePort, _ := strings.Cut(databaseAddress, ":")
	fmt.Println(os.Getenv("CNAB_ACTION"), os.Getenv("CNAB_BUNDLE_NAME"), os.Getenv("CNAB_BUNDLE_VERSION"), databaseHost, databasePort)

	if err := writeURLOutput(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

// writeURLOutput writes the output url, if the bundle has it.
func writeURLOutput() error {
	bundleJSON, err := os.ReadFile("/cnab/bundle.json")
	if err != nil {
		return err
	}
	if !bytes.Contains(bundleJSON, []byte("/cnab/app/outputs/url")) {
		return nil
	}
	if err := os.MkdirAll("/cnab/app/outputs", 0o755); err != nil {
		return err
	}
	return os.WriteFile("/cnab/app/outputs/url", []byte("postgres://database:"+os.Getenv("PORT")), 0o644)
}
