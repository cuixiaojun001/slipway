package naming

import "testing"

func TestValidateProjectName(t *testing.T) {
	valid := []string{"a", "my-app", "todo-2", "a012345678901234567890123456789012345678"}
	for _, n := range valid {
		if err := ValidateProjectName(n); err != nil {
			t.Errorf("ValidateProjectName(%q) = %v, want nil", n, err)
		}
	}
	invalid := map[string]string{
		"empty":            "",
		"uppercase":        "MyApp",
		"underscore":       "my_app",
		"leading hyphen":   "-my-app",
		"trailing hyphen":  "my-app-",
		"space":            "my app",
		"too long":         "a01234567890123456789012345678901234567890",
		"chinese":          "我的应用",
		"path traversal":   "../etc",
	}
	for label, n := range invalid {
		if err := ValidateProjectName(n); err == nil {
			t.Errorf("%s: ValidateProjectName(%q) = nil, want error", label, n)
		}
	}
}

func TestDerivedNames(t *testing.T) {
	if got := Namespace(7); got != "prj-7" {
		t.Errorf("Namespace = %q", got)
	}
	if got := AppName("my-app"); got != "app-my-app" {
		t.Errorf("AppName = %q", got)
	}
	if got := EnvSecretName(7); got != "prj-7-env" {
		t.Errorf("EnvSecretName = %q", got)
	}
	if got := DBSecretName(7); got != "prj-7-db" {
		t.Errorf("DBSecretName = %q", got)
	}
}
