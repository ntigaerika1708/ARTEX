// Package specialist is the optional adapter for an already-running Decepticon
// engine. ARTEX stays the console: this package maps a task's operator-approved
// scope into a Rules of Engagement document, refuses unsafe starts, and talks
// to the engine over its published HTTP API. It does not run tools, mount a
// Docker socket, or re-export the engine to workers.
//
// The engine is off until the operator sets ARTEX_DECEPTICON_URL. Token and
// workspace are optional. An empty URL yields a disabled client.
package specialist

import (
	"os"
	"strings"
)

const (
	envURL       = "ARTEX_DECEPTICON_URL"
	envToken     = "ARTEX_DECEPTICON_TOKEN"
	envWorkspace = "ARTEX_DECEPTICON_WORKSPACE"
)

// Config is the optional Decepticon connection. Every field is empty by default.
type Config struct {
	URL       string
	Token     string
	Workspace string
}

// FromEnv reads ARTEX_DECEPTICON_URL, ARTEX_DECEPTICON_TOKEN and
// ARTEX_DECEPTICON_WORKSPACE. Missing variables stay empty.
func FromEnv() Config {
	return Config{
		URL:       strings.TrimSpace(os.Getenv(envURL)),
		Token:     strings.TrimSpace(os.Getenv(envToken)),
		Workspace: strings.TrimSpace(os.Getenv(envWorkspace)),
	}
}

// Configured reports whether a base URL is set.
func (c Config) Configured() bool {
	return strings.TrimSpace(c.URL) != ""
}
