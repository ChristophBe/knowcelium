package registry

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// ValidateInfo checks what a service says about itself: a kind, a title, the
// contract version v1 and a settings schema Knowcelium can build forms and
// checks from.
func ValidateInfo(contractVersions []string, info Info) error {
	switch {
	case !kindPattern.MatchString(info.Kind):
		return fmt.Errorf("the service's kind %q must be lowercase letters, digits and underscores, starting with a letter (at most 32 characters)", info.Kind)
	case info.Title == "" || len(info.Title) > 200:
		return errors.New("the service must give a title of at most 200 characters")
	case len(info.Description) > 2000 || len(info.Version) > 100:
		return errors.New("the service's description or version is too long")
	case !slices.Contains(contractVersions, "v1"):
		return errors.New("the service does not implement contract version v1")
	}
	if _, err := parseSchema(info.Schema); err != nil {
		return fmt.Errorf("the service's settings schema is not supported: %w", err)
	}
	return nil
}
