package config

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var portNamePattern = regexp.MustCompile(`^[a-z0-9_]+$`)

// PortNames returns the names of the extra ports in Ports, sorted. Grove
// allocates them in this order.
func (c Config) PortNames() []string {
	return slices.Sorted(maps.Keys(c.Ports))
}

// PortEnvName returns the variable that holds the named port in hooks and
// grove exec, such as GROVE_PORT_API for "api".
func PortEnvName(name string) string {
	return "GROVE_PORT_" + strings.ToUpper(name)
}

// validatePorts rejects port names that do not map to a valid variable name
// and .env variables that two ports would both rewrite.
func (c Config) validatePorts() error {
	owner := make(map[string]string)
	for _, name := range c.PortEnv {
		owner[name] = "portEnv"
	}
	for _, name := range c.PortNames() {
		if !portNamePattern.MatchString(name) {
			return fmt.Errorf(".groverc.json: port name %q must contain only lowercase letters, digits, and underscores", name)
		}
		if name == "port" {
			return fmt.Errorf(".groverc.json: port name %q is reserved for the primary port", name)
		}
		for _, envName := range c.Ports[name] {
			where := "ports." + name
			if prev, ok := owner[envName]; ok {
				if prev == where {
					return fmt.Errorf(".groverc.json: variable %q is listed twice in %s", envName, where)
				}
				return fmt.Errorf(".groverc.json: variable %q is listed in both %s and %s", envName, prev, where)
			}
			owner[envName] = where
		}
	}
	return nil
}
