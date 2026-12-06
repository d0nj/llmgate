package gateway

import "llmgate/internal/combo"

type Config struct {
	ClientKeys []string
	Providers  map[string][]string
	Aliases    map[string]string
	Combos     map[string]combo.Combo
}
