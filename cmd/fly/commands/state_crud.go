package commands

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// StateContainer is the platform's storage/state.State model.
type StateContainer struct {
	ID            string                 `json:"id"`
	TenantID      string                 `json:"tenant_id"`
	Name          string                 `json:"name"`
	FullPath      string                 `json:"full_path"`
	FunctionID    string                 `json:"function_id,omitempty"`
	StorageType   string                 `json:"storage_type"`
	TTLDays       int                    `json:"ttl_days"`
	MaxSizeMB     int                    `json:"max_size_mb"`
	IsVersioned   bool                   `json:"is_versioned"`
	IsEncrypted   bool                   `json:"is_encrypted"`
	IsPublic      bool                   `json:"is_public"`
	Description   string                 `json:"description,omitempty"`
	Tags          map[string]interface{} `json:"tags,omitempty"`
	StorageUsedMB int64                  `json:"storage_used_mb"`
	CreatedAt     string                 `json:"created_at"`
	UpdatedAt     string                 `json:"updated_at"`
}

type StateListResponse struct {
	States []StateContainer `json:"states"`
	Total  int              `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
}

// StateValue is the platform's storage/state.StateValue model.
type StateValue struct {
	ID          string                 `json:"id"`
	StateID     string                 `json:"state_id"`
	Key         string                 `json:"key"`
	Value       map[string]interface{} `json:"value"`
	IsEncrypted bool                   `json:"is_encrypted"`
	Version     int                    `json:"version"`
	ContentHash string                 `json:"content_hash,omitempty"`
	ExpiresAt   string                 `json:"expires_at,omitempty"`
	CreatedBy   string                 `json:"created_by,omitempty"`
	CreatedAt   string                 `json:"created_at,omitempty"`
}

// stateEscapedPath percent-encodes a container full_path ("<tenant>/<name>")
// as one URL segment, matching the platform router's UseEncodedPath +
// statePathFromRequest unescape.
func stateEscapedPath(fullPath string) string {
	return url.PathEscape(fullPath)
}

// defaultStateName returns the --state flag value or the manifest name.
func defaultStateName(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if manifest, err := LoadManifest(""); err == nil && manifest.Name != "" {
		return manifest.Name, nil
	}
	return "", fmt.Errorf("no state name given\n   → Pass --state <name> or run in a directory with functionfly.jsonc")
}

// listStateContainers fetches all accessible state containers (paginated).
func listStateContainers(client *APIClient) ([]StateContainer, int, error) {
	var all []StateContainer
	total := 0
	const pageSize = 100
	for offset := 0; offset < 10000; offset += pageSize {
		var resp StateListResponse
		path := fmt.Sprintf("/v1/state?limit=%d&offset=%d", pageSize, offset)
		if err := client.Get(path, &resp); err != nil {
			return nil, 0, err
		}
		total = resp.Total
		all = append(all, resp.States...)
		if len(resp.States) < pageSize || (total > 0 && len(all) >= total) {
			break
		}
	}
	return all, total, nil
}

// resolveStateContainer finds a container by name, full_path, or id.
func resolveStateContainer(client *APIClient, name string) (*StateContainer, error) {
	states, _, err := listStateContainers(client)
	if err != nil {
		return nil, fmt.Errorf("could not list state containers: %w", err)
	}
	for i := range states {
		s := &states[i]
		if s.Name == name || s.FullPath == name || s.ID == name {
			return s, nil
		}
	}
	return nil, fmt.Errorf("state container %q not found\n   → Create it with: ff state create %s\n   → Or list containers: ff state list", name, name)
}

func stateValuePath(c *StateContainer, key string) string {
	p := "/v1/state/" + stateEscapedPath(c.FullPath) + "/value"
	if key != "" {
		p += "?key=" + url.QueryEscape(key)
	}
	return p
}

// --- list ---

func newStateListCmd() *cobra.Command {
	var asJSON bool
	var limit int
	var offset int
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List state containers",
		Long:    `List state containers in your tenant (GET /v1/state).`,
		Example: `  ff state list
  ff state list --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStateList(limit, offset, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&limit, "limit", 100, "Maximum containers to return")
	cmd.Flags().IntVar(&offset, "offset", 0, "Offset for pagination")
	return cmd
}

func runStateList(limit, offset int, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	if limit < 1 {
		limit = 20
	}
	var resp StateListResponse
	path := fmt.Sprintf("/v1/state?limit=%d&offset=%d", limit, offset)
	if err := client.Get(path, &resp); err != nil {
		return fmt.Errorf("could not list state: %w", err)
	}
	if asJSON || WantJSON() {
		printJSON(resp)
		return nil
	}
	if len(resp.States) == 0 {
		fmt.Println("No state containers found.")
		fmt.Println("   → Create one with: ff state create <name>")
		return nil
	}
	fmt.Printf("\nState containers (%d of %d)\n\n", len(resp.States), resp.Total)
	fmt.Printf("  %-24s  %-14s  %-6s  %-8s  %-6s  %s\n", "NAME", "STORAGE", "TTL(d)", "MAX(MB)", "ENC", "UPDATED")
	fmt.Println("  " + strings.Repeat("-", 88))
	for _, s := range resp.States {
		enc := "no"
		if s.IsEncrypted {
			enc = "yes"
		}
		updated := shortTime(s.UpdatedAt)
		fmt.Printf("  %-24s  %-14s  %-6d  %-8d  %-6s  %s\n",
			truncateString(s.Name, 24), s.StorageType, s.TTLDays, s.MaxSizeMB, enc, updated)
	}
	fmt.Println()
	return nil
}

// --- create ---

func newStateCreateCmd() *cobra.Command {
	var asJSON bool
	var storageType string
	var ttlDays int
	var maxSizeMB int
	var description string
	var public bool
	var unencrypted bool
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a state container",
		Long: `Create a state container (POST /v1/state). Containers are encrypted at
rest by default; pass --unencrypted to opt out.`,
		Example: `  ff state create my-state
  ff state create my-state --ttl-days 30 --max-size-mb 10
  ff state create my-state --public --description "shared cache"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStateCreate(args[0], storageType, ttlDays, maxSizeMB, description, public, unencrypted, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&storageType, "storage-type", "keyvalue", "Storage type: keyvalue, document, timeseries, graph")
	cmd.Flags().IntVar(&ttlDays, "ttl-days", 0, "Retention in days (0 = forever)")
	cmd.Flags().IntVar(&maxSizeMB, "max-size-mb", 0, "Maximum size in MB (0 = platform default)")
	cmd.Flags().StringVar(&description, "description", "", "Container description")
	cmd.Flags().BoolVar(&public, "public", false, "Make the container public")
	cmd.Flags().BoolVar(&unencrypted, "unencrypted", false, "Disable encryption at rest (not recommended)")
	return cmd
}

func runStateCreate(name, storageType string, ttlDays, maxSizeMB int, description string, public, unencrypted, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	if name == "" || strings.Contains(name, "/") {
		return fmt.Errorf("state name must be a non-empty single segment without '/'")
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	body := map[string]interface{}{
		"name":             name,
		"storage_type":     storageType,
		"is_public":        public,
		"is_encrypted":     !unencrypted,
		"is_encrypted_set": true,
	}
	if ttlDays > 0 {
		body["ttl_days"] = ttlDays
	}
	if maxSizeMB > 0 {
		body["max_size_mb"] = maxSizeMB
	}
	if description != "" {
		body["description"] = description
	}
	var created StateContainer
	if err := client.Post("/v1/state", body, &created); err != nil {
		return fmt.Errorf("could not create state container %q: %w", name, err)
	}
	if asJSON || WantJSON() {
		printJSON(created)
		return nil
	}
	fmt.Printf("✅ Created state container\n")
	fmt.Printf("   Name:      %s\n", created.Name)
	fmt.Printf("   Full path: %s\n", created.FullPath)
	fmt.Printf("   ID:        %s\n", created.ID)
	return nil
}

// --- get ---

func newStateGetCmd() *cobra.Command {
	var asJSON bool
	var raw bool
	var stateName string
	cmd := &cobra.Command{
		Use:   "get <key>",
		Short: "Get a state value",
		Long: `Get the value for a key in a state container. Use --raw to print only
the value (for piping) and --state to target a container (defaults to the
functionfly.jsonc name).

The platform returns the stored JSON object; if "state set" wrapped a scalar
as {"value": ...}, --raw prints that scalar.`,
		Example: `  ff state get my-key --state my-state
  ff state get my-key --state my-state --raw | jq .
  ff state get my-key --state my-state --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStateGet(args[0], stateName, asJSON, raw)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().BoolVar(&raw, "raw", false, "Print only the value (for piping)")
	cmd.Flags().StringVar(&stateName, "state", "", "State container name (default: manifest name)")
	return cmd
}

func runStateGet(key, stateName string, asJSON, raw bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	name, err := defaultStateName(stateName)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	container, err := resolveStateContainer(client, name)
	if err != nil {
		return err
	}
	var value StateValue
	if err := client.Get(stateValuePath(container, key), &value); err != nil {
		return fmt.Errorf("could not get state key %q: %w", key, err)
	}
	if raw {
		printStateRawValue(value.Value)
		return nil
	}
	if asJSON || WantJSON() {
		printJSON(value)
		return nil
	}
	fmt.Printf("\n  State:     %s\n", container.Name)
	fmt.Printf("  Key:       %s\n", value.Key)
	fmt.Printf("  Version:   %d\n", value.Version)
	if value.ExpiresAt != "" {
		fmt.Printf("  Expires:   %s\n", value.ExpiresAt)
	}
	if value.CreatedAt != "" {
		fmt.Printf("  Created:   %s\n", value.CreatedAt)
	}
	fmt.Printf("  Value:\n")
	printStateValueObject(value.Value)
	fmt.Println()
	return nil
}

// printStateRawValue prints scalars directly and objects as JSON.
func printStateRawValue(m map[string]interface{}) {
	if len(m) == 1 {
		if inner, ok := m["value"]; ok {
			switch t := inner.(type) {
			case string:
				fmt.Println(t)
				return
			default:
				data, _ := json.Marshal(t)
				fmt.Println(string(data))
				return
			}
		}
	}
	data, _ := json.MarshalIndent(m, "", "  ")
	fmt.Println(string(data))
}

func printStateValueObject(m map[string]interface{}) {
	if len(m) == 0 {
		fmt.Println("    (empty object)")
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := make(map[string]interface{}, len(m))
	for _, k := range keys {
		ordered[k] = m[k]
	}
	data, _ := json.MarshalIndent(ordered, "", "  ")
	for _, line := range strings.Split(string(data), "\n") {
		fmt.Printf("    %s\n", line)
	}
}

// --- set ---

func newStateSetCmd() *cobra.Command {
	var asJSON bool
	var expiresInDays int
	var stateName string
	cmd := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Set a state value",
		Long: `Set or update a state key (PUT /v1/state/{path}/value?key=...).

The platform stores values as JSON objects. If <value> is a JSON object it is
stored as-is; any other value (string, number, array) is wrapped as
{"value": <value>}. Use --expires-in-days to expire the value.`,
		Example: `  ff state set counter '{"count": 42}' --state my-state
  ff state set greeting hello --state my-state
  ff state set session-id abc123 --state my-state --expires-in-days 7`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStateSet(args[0], args[1], stateName, expiresInDays, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().IntVar(&expiresInDays, "expires-in-days", 0, "Expire the value after N days (0 = no expiry)")
	cmd.Flags().StringVar(&stateName, "state", "", "State container name (default: manifest name)")
	return cmd
}

// stateValueObject converts a CLI value string into the JSON object the
// platform API requires.
func stateValueObject(raw string) map[string]interface{} {
	var parsed interface{}
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		if obj, ok := parsed.(map[string]interface{}); ok {
			return obj
		}
		return map[string]interface{}{"value": parsed}
	}
	return map[string]interface{}{"value": raw}
}

func runStateSet(key, value, stateName string, expiresInDays int, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	name, err := defaultStateName(stateName)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	container, err := resolveStateContainer(client, name)
	if err != nil {
		return err
	}
	obj := stateValueObject(value)
	body := map[string]interface{}{"value": obj}
	if expiresInDays > 0 {
		body["expires_in_days"] = expiresInDays
	}
	var stored StateValue
	if err := client.Put(stateValuePath(container, key), body, &stored); err != nil {
		return fmt.Errorf("could not set state key %q: %w", key, err)
	}
	if asJSON || WantJSON() {
		printJSON(stored)
		return nil
	}
	fmt.Printf("✅ %s — %s = %s\n", container.Name, key, truncateValue(value, 60))
	if expiresInDays > 0 {
		fmt.Printf("   Expires in %d day(s)\n", expiresInDays)
	}
	return nil
}

// --- delete value ---

func newStateDeleteCmd() *cobra.Command {
	var force bool
	var asJSON bool
	var stateName string
	cmd := &cobra.Command{
		Use:     "delete <key>",
		Aliases: []string{"del"},
		Short:   "Delete a state value",
		Long:    `Delete a key's value from a state container (DELETE /v1/state/{path}/value?key=...). Requires confirmation unless --force is used.`,
		Example: `  ff state delete my-key --state my-state
  ff state delete my-key --state my-state --force`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStateDelete(args[0], stateName, force, asJSON)
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Skip confirmation prompt")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	cmd.Flags().StringVar(&stateName, "state", "", "State container name (default: manifest name)")
	return cmd
}

func runStateDelete(key, stateName string, force, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	name, err := defaultStateName(stateName)
	if err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	container, err := resolveStateContainer(client, name)
	if err != nil {
		return err
	}
	if !force && !YesMode && IsInteractive() {
		if !PromptConfirm(fmt.Sprintf("Delete state key %q from %s?", key, container.Name), false) {
			fmt.Println("Aborted.")
			return nil
		}
	}
	if err := client.Delete(stateValuePath(container, key), nil); err != nil {
		return fmt.Errorf("could not delete state key %q: %w", key, err)
	}
	if asJSON || WantJSON() {
		printJSON(map[string]interface{}{"success": true, "state": container.Name, "key": key, "deleted": true})
		return nil
	}
	fmt.Printf("✅ Deleted %s — %s\n", container.Name, key)
	return nil
}

// --- remove container ---

func newStateRemoveCmd() *cobra.Command {
	var force bool
	var asJSON bool
	cmd := &cobra.Command{
		Use:     "remove <name>",
		Aliases: []string{"rm"},
		Short:   "Delete a state container",
		Long:    `Delete an entire state container and its values (DELETE /v1/state/{path}). Requires confirmation unless --force is used.`,
		Example: `  ff state remove my-state
  ff state remove my-state --force`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStateRemove(args[0], force, asJSON)
		},
	}
	cmd.Flags().BoolVarP(&force, "force", "f", false, "Skip confirmation prompt")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func runStateRemove(name string, force, asJSON bool) error {
	if _, err := requireAuth(); err != nil {
		return err
	}
	client, err := NewAPIClient()
	if err != nil {
		return err
	}
	container, err := resolveStateContainer(client, name)
	if err != nil {
		return err
	}
	if !force && !YesMode && IsInteractive() {
		if !PromptConfirm(fmt.Sprintf("Delete state container %q and ALL of its values? This cannot be undone.", container.Name), false) {
			fmt.Println("Aborted.")
			return nil
		}
	}
	if err := client.Delete("/v1/state/"+stateEscapedPath(container.FullPath), nil); err != nil {
		return fmt.Errorf("could not delete state container %q: %w", container.Name, err)
	}
	if asJSON || WantJSON() {
		printJSON(map[string]interface{}{"success": true, "state": container.Name, "deleted": true})
		return nil
	}
	fmt.Printf("✅ Deleted state container %s\n", container.Name)
	return nil
}

// --- helpers ---

func truncateValue(s string, max int) string {
	return truncateString(s, max)
}

func shortTime(ts string) string {
	if ts == "" {
		return "-"
	}
	if len(ts) >= 19 && strings.Contains(ts, "T") {
		return ts[:19]
	}
	return ts
}
