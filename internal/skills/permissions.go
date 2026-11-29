package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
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
	writePath := path
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		writePath, err = filepath.EvalSymlinks(path)
		if err != nil {
			return result, fmt.Errorf("resolve %s: %w", path, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return result, fmt.Errorf("inspect %s: %w", path, err)
	}
	settings := map[string]json.RawMessage{}
	mode := os.FileMode(0600)
	existing, err := os.ReadFile(writePath)
	var originalInfo os.FileInfo
	switch {
	case err == nil:
		result.Action = Unchanged
		if err := json.Unmarshal(existing, &settings); err != nil || settings == nil {
			return result, fmt.Errorf("parse %s: expected a JSON object: %v", path, err)
		}
		info, err := os.Stat(writePath)
		if err != nil {
			return result, err
		}
		originalInfo = info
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
	if err := replaceClaudeSettings(writePath, existing, originalInfo, body, mode); err != nil {
		return result, err
	}
	if result.Action == Unchanged {
		result.Action = Replaced
	}
	return result, nil
}

// replaceClaudeSettings serializes Bosun writers and refuses to replace a
// settings snapshot changed by another editor after the caller read it.
func replaceClaudeSettings(path string, original []byte, originalInfo os.FileInfo, body []byte, mode os.FileMode) error {
	return replaceClaudeSettingsWithHook(path, original, originalInfo, body, mode, nil)
}

func replaceClaudeSettingsWithHook(path string, original []byte, originalInfo os.FileInfo, body []byte, mode os.FileMode, beforeReplace func()) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".bosun.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for Claude settings lock: %s", path)
		}
		time.Sleep(25 * time.Millisecond)
	}
	defer unix.Flock(int(lock.Fd()), unix.LOCK_UN)
	tmp, err := os.CreateTemp(filepath.Dir(path), ".bosun-settings-*")
	if err != nil {
		return err
	}
	keepDisplaced := false
	defer func() {
		if !keepDisplaced {
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	current, readErr := os.ReadFile(path)
	currentInfo, statErr := os.Stat(path)
	if originalInfo == nil {
		if !os.IsNotExist(readErr) || !os.IsNotExist(statErr) {
			return fmt.Errorf("Claude settings changed during bosun init: %s; retry", path)
		}
	} else if readErr != nil || statErr != nil || !bytes.Equal(current, original) || !os.SameFile(originalInfo, currentInfo) {
		return fmt.Errorf("Claude settings changed during bosun init: %s; retry", path)
	}
	if beforeReplace != nil {
		beforeReplace()
	}
	if originalInfo == nil {
		// Link creates the destination only if it is still absent.
		if err := os.Link(tmp.Name(), path); err != nil {
			return fmt.Errorf("create Claude settings only if absent: %w", err)
		}
		return nil
	}
	// An exchange retains the displaced file at tmp.Name() so an editor save
	// during the final check cannot be silently destroyed.
	if err := exchangeClaudeSettings(tmp.Name(), path); err != nil {
		return fmt.Errorf("exchange Claude settings: %w", err)
	}
	displaced, readErr := os.ReadFile(tmp.Name())
	displacedInfo, statErr := os.Stat(tmp.Name())
	if readErr != nil || statErr != nil || !bytes.Equal(displaced, original) || !os.SameFile(originalInfo, displacedInfo) {
		keepDisplaced = true
		return fmt.Errorf("Claude settings changed during bosun init; displaced version preserved at %s; reconcile it with %s", tmp.Name(), path)
	}
	return nil
}
