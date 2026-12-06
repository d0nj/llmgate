package provider

import "encoding/json"

type Registry struct {
	providers []*Provider
	byKey     map[string]*Provider
}

func NewRegistry(providers []Provider) *Registry {
	return indexRegistry(providers)
}

func newRegistry(data []byte) *Registry {
	var providers []Provider
	if err := json.Unmarshal(data, &providers); err != nil {
		panic("provider: invalid registry: " + err.Error())
	}
	return indexRegistry(providers)
}

func indexRegistry(providers []Provider) *Registry {
	r := &Registry{
		providers: make([]*Provider, len(providers)),
		byKey:     make(map[string]*Provider, len(providers)*3),
	}
	for i := range providers {
		p := &providers[i]
		r.providers[i] = p
		r.byKey[p.ID] = p
		if p.Alias != "" {
			r.byKey[p.Alias] = p
		}
		for _, alias := range p.Aliases {
			if alias != "" {
				r.byKey[alias] = p
			}
		}
	}
	return r
}

func (r *Registry) Provider(idOrAlias string) *Provider {
	if r == nil {
		return nil
	}
	return r.byKey[idOrAlias]
}
