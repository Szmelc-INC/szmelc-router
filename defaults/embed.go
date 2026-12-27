// Package defaults exposes the embedded YAML data files that serve as the
// baseline configuration for szmelc-router.
//
// Rebuild with different defaults:
//
//	go build -ldflags "-X github.com/Szmelc-INC/szmelc-router/defaults.CustomProvidersYAML=…"
//
// …or simply replace the .yaml files before running `make build`.
package defaults

import _ "embed"

//go:embed providers.yaml
var ProvidersYAML []byte

//go:embed routes.yaml
var RoutesYAML []byte

//go:embed agentic.yaml
var AgenticYAML []byte

// AccountsYAML lists the services the account-provisioning agent may sign
// up for (`szmelc-router accounts`).
//
//go:embed accounts.yaml
var AccountsYAML []byte

// AccountsPrompt is the account-provisioning agent's prompt template.
//
//go:embed account-provisioning.md
var AccountsPrompt []byte
