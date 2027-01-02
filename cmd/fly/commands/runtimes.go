package commands

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

// RuntimeDescriptor mirrors one entry of GET /v1/registry/runtimes
// (functionfly/internal/api/handlers/registry/runtimes_handler.go).
type RuntimeDescriptor struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Language    string   `json:"language"`
	Versions    []string `json:"versions,omitempty"`
	Engine      string   `json:"engine"`
	Status      string   `json:"status"`
	EOL         string   `json:"eol,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	Publishable bool     `json:"publishable"`
}

type runtimeListResponse struct {
	Runtimes   []RuntimeDescriptor `json:"runtimes"`
	Deprecated []RuntimeDescriptor `json:"deprecated,omitempty"`
	Default    string              `json:"default"`
}

func NewRuntimesCmd() *cobra.Command {
	var asJSON bool
	var includeDeprecated bool
	cmd := &cobra.Command{
		Use:   "runtimes",
		Short: "List the function runtimes the platform accepts at publish",
		Long: `List every runtime string accepted by the platform publish gate
(GET /v1/registry/runtimes), straight from the platform's canonical registry.

The list is public: no login is required.`,
		Example: `  ff runtimes
  ff runtimes --json
  ff runtimes --include-deprecated`,
		RunE: func(cmd *cobra.Command, args []string) error {
			token := ""
			if creds, err := LoadCredentials(); err == nil && creds != nil {
				token = creds.Token
			}
			client, err := NewAPIClientWithToken(token)
			if err != nil {
				return err
			}
			path := "/v1/registry/runtimes"
			if includeDeprecated {
				path += "?include_deprecated=true"
			}
			var resp runtimeListResponse
			if err := client.Get(path, &resp); err != nil {
				return fmt.Errorf("could not fetch runtimes: %w", err)
			}

			if asJSON || WantJSON() {
				printJSON(resp)
				return nil
			}

			w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tLANGUAGE\tVERSIONS\tSTATUS\tEOL\tNOTE")
			for _, r := range resp.Runtimes {
				note := ""
				if r.ID == resp.Default {
					note = "default"
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
					r.ID, r.Language, strings.Join(r.Versions, ","), r.Status, dash(r.EOL), note)
			}
			if includeDeprecated {
				for _, r := range resp.Deprecated {
					note := "deprecated"
					if r.Replacement != "" {
						note += " → " + r.Replacement
					}
					fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
						r.ID, r.Language, strings.Join(r.Versions, ","), r.Status, dash(r.EOL), note)
				}
			}
			if err := w.Flush(); err != nil {
				return err
			}
			if !includeDeprecated && len(resp.Deprecated) > 0 {
				fmt.Printf("\n%d deprecated runtime(s) hidden — use --include-deprecated to show them.\n", len(resp.Deprecated))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&includeDeprecated, "include-deprecated", false, "Also list deprecated (non-publishable) runtimes")
	return cmd
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
