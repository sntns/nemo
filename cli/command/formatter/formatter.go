// Package formatter writes what the commands print: JSON for scripts, text for people.
package formatter

import (
	"cmp"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sntns/nemo/pkg/cnab"
	"github.com/spf13/cobra"
)

// Render prints the record of the runs as JSON on stdout with --json, even
// when one failed: the progress on stderr is for people, this for scripts.
func Render(cmd *cobra.Command, record any, err error) error {
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		encoder := json.NewEncoder(cmd.OutOrStdout())
		encoder.SetIndent("", "  ")
		if encodeErr := encoder.Encode(record); encodeErr != nil && err == nil {
			err = encodeErr
		}
	}
	return err
}

// LastAction is how the last action went: installed, upgrade failed…
func LastAction(action, result string) string {
	if result == cnab.StatusSucceeded {
		return cmp.Or(Past(action), action)
	}
	return action + " " + result
}

// Ago is how long ago the time was, roughly.
func Ago(then, now time.Time) string {
	elapsed := now.Sub(then)
	switch {
	case then.IsZero():
		return ""
	case elapsed < time.Minute:
		return "just now"
	case elapsed < time.Hour:
		return fmt.Sprintf("%dm ago", int(elapsed.Minutes()))
	case elapsed < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(elapsed.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(elapsed.Hours()/24))
	}
}

// Past is how an action reads once done.
func Past(action string) string {
	return map[string]string{"install": "installed", "upgrade": "upgraded", "uninstall": "uninstalled"}[action]
}
