package permissions

import "testing"

// Regression: FromSettings must validate rule.Path with doublestar (matching matchesPath)
// so invalid brace patterns fail closed at config load rather than silently failing open at runtime.
func TestFromSettingsRejectsInvalidDoublestarPathGlob(t *testing.T) {
	_, err := FromSettings(map[string]any{
		"mode": "enforce",
		"rules": []any{
			map[string]any{
				"tool":   "read",
				"path":   "/workspace/{.env,secrets",
				"action": "deny",
			},
		},
	})
	if err == nil {
		t.Fatal("expected FromSettings to reject invalid doublestar brace pattern, got nil")
	}
}
