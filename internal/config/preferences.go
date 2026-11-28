package config

// PreferenceKeys is the allow-list of Fyne Preferences keys (docs/security.md
// R-AR-1, F6): UI layout values only, never message data, IDs or secrets.
// Only internal/ui/preferences.go may call Preferences(), and only with these
// keys; scripts/check-rules.sh forbids the call everywhere else. Empty: v1
// stores no preference yet.
var PreferenceKeys = []string{}
