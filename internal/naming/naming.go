package naming

import (
	"fmt"
	"regexp"
)

var projectName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// ValidateProjectName accepts lowercase DNS labels of up to 40 characters so that
// names derived from it (app-<name>, prj-<id>-env) stay under Kubernetes' 63-character limit.
func ValidateProjectName(name string) error {
	if !projectName.MatchString(name) {
		return fmt.Errorf("project name %q must be 1-40 characters of lowercase letters, digits or hyphens, starting and ending with a letter or digit", name)
	}
	return nil
}

func Namespace(projectID int64) string { return fmt.Sprintf("prj-%d", projectID) }

func AppName(projectName string) string { return "app-" + projectName }

func EnvSecretName(projectID int64) string { return fmt.Sprintf("prj-%d-env", projectID) }

func DBSecretName(projectID int64) string { return fmt.Sprintf("prj-%d-db", projectID) }
