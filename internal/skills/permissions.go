package skills

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

var claudeReviewGrants = []string{
	"Bash(bosun help:*)",
	"Bash(bosun review:*)",
	"Bash(bosun review-status:*)",
	"Bash(bosun review-result:*)",
}

// InstallPermissions installs persistent command grants for both agents.
// Codex's dedicated rules file preserves user edits unless force is requested.
// Claude's shared settings file is merged and never replaced wholesale.
func InstallPermissions(targets []Target, force bool) ([]Result, error) {
	want, err := assets.ReadFile("assets/bosun-review.rules")
	if err != nil {
		return nil, err
	}
	var results []Result
	for _, target := range targets {
		if target.Name == "claude" {
			result, err := installClaudePermissions(target)
			if err != nil {
				return results, err
			}
			results = append(results, result)
			continue
		}
		if target.Name != "codex" {
			continue
		}
		path := filepath.Join(target.Dir, "rules", "bosun-review.rules")
		action := Installed
		existing, err := os.ReadFile(path)
		switch {
		case err == nil && bytes.Equal(existing, want):
			action = Unchanged
		case err == nil && !force:
			action = Kept
		case err == nil:
			action = Replaced
		case !os.IsNotExist(err):
			return results, fmt.Errorf("read %s: %w", path, err)
		}
		if action == Installed || action == Replaced {
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return results, err
			}
			if err := os.WriteFile(path, want, 0644); err != nil {
				return results, err
			}
		}
		results = append(results, Result{Target: target, Path: path, Action: action})
	}
	return results, nil
}

func installClaudePermissions(target Target) (Result, error) {
	path := filepath.Join(target.Dir, "settings.json")
	result := Result{Target: target, Path: path, Action: Installed}
	settings := map[string]json.RawMessage{}
	mode := os.FileMode(0600)
	existing, err := os.ReadFile(path)
	switch {
	case err == nil:
		result.Action = Unchanged
		if err := json.Unmarshal(existing, &settings); err != nil || settings == nil {
			return result, fmt.Errorf("parse %s: expected a JSON object: %v", path, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			return result, err
		}
		mode = info.Mode().Perm()
	case !os.IsNotExist(err):
		return result, fmt.Errorf("read %s: %w", path, err)
	}
	permissions := map[string]json.RawMessage{}
	if raw, ok := settings["permissions"]; ok {
		if err := json.Unmarshal(raw, &permissions); err != nil || permissions == nil {
			return result, fmt.Errorf("parse %s permissions: expected a JSON object: %v", path, err)
		}
	}
	var allow []string
	if raw, ok := permissions["allow"]; ok {
		if err := json.Unmarshal(raw, &allow); err != nil || allow == nil {
			return result, fmt.Errorf("parse %s permissions.allow: expected a string array: %v", path, err)
		}
	}
	seen := make(map[string]bool, len(allow))
	for _, grant := range allow {
		seen[grant] = true
	}
	changed := err != nil // settings file did not exist
	for _, grant := range claudeReviewGrants {
		if !seen[grant] {
			allow = append(allow, grant)
			changed = true
		}
	}
	if !changed {
		return result, nil
	}
	allowJSON, err := json.Marshal(allow)
	if err != nil {
		return result, err
	}
	permissions["allow"] = allowJSON
	permissionsJSON, err := json.Marshal(permissions)
	if err != nil {
		return result, err
	}
	settings["permissions"] = permissionsJSON
	body, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return result, err
	}
	body = append(body, '\n')
	if err := os.MkdirAll(target.Dir, 0755); err != nil {
		return result, err
	}
	tmp, err := os.CreateTemp(target.Dir, ".bosun-settings-*")
	if err != nil {
		return result, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return result, err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return result, err
	}
	if err := tmp.Close(); err != nil {
		return result, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return result, err
	}
	if result.Action == Unchanged {
		result.Action = Replaced
	}
	return result, nil
}
