package provider

import (
	"fmt"
	"strings"

	"llmgate/internal/modelid"
	"llmgate/internal/types"
)

func (r *Registry) Resolve(modelStr string, aliases map[string]string, source types.Format) (*Route, error) {
	return r.resolve(modelStr, aliases, source, true)
}

func (r *Registry) resolve(modelStr string, aliases map[string]string, source types.Format, followAlias bool) (*Route, error) {
	if modelStr == "" {
		return nil, fmt.Errorf("model is required")
	}

	if followAlias {
		if target, ok := aliases[modelStr]; ok {
			return r.resolve(target, aliases, source, false)
		}
	}

	var p *Provider
	var model string
	if slash := strings.IndexByte(modelStr, '/'); slash >= 0 {
		prefix := modelStr[:slash]
		p = r.Provider(prefix)
		if p == nil {
			return nil, fmt.Errorf("unknown provider %q in model %q", prefix, modelStr)
		}
		model = modelStr[slash+1:]
	} else {
		name := inferProvider(modelStr)
		p = r.Provider(name)
		if p == nil {
			return nil, fmt.Errorf("provider %q is not configured for model %q", name, modelStr)
		}
		model = modelStr
	}

	routeModel := findModel(p, model)
	unlisted := routeModel == nil
	if routeModel == nil {
		routeModel = &Model{ID: model, Name: model, Kind: "llm"}
	}

	route := &Route{
		Provider:   p,
		Model:      routeModel,
		UpstreamID: routeModel.UpstreamID,
		Target:     routeModel.TargetFormat,
		Unlisted:   unlisted,
	}
	if route.UpstreamID == "" {
		route.UpstreamID = routeModel.ID
	}

	if len(p.Transports) > 0 {
		transport := &p.Transports[0]
		for i := range p.Transports {
			if p.Transports[i].Format == source {
				transport = &p.Transports[i]
				break
			}
		}
		route.Target = transport.Format
		route.Transport = transport
	} else if route.Target == "" {
		route.Target = p.Format
	}

	return route, nil
}

func findModel(p *Provider, model string) *Model {
	for i := range p.Models {
		if p.Models[i].ID == model {
			return &p.Models[i]
		}
	}
	for i := range p.Models {
		if modelid.Equal(p.Models[i].ID, model) {
			return &p.Models[i]
		}
	}
	return nil
}

func inferProvider(model string) string {
	name := strings.ToLower(model)
	switch {
	case strings.HasPrefix(name, "claude-"):
		return "anthropic"
	case strings.HasPrefix(name, "gemini-"):
		return "gemini"
	case strings.HasPrefix(name, "gpt-"):
		return "openai"
	case strings.HasPrefix(name, "o1"), strings.HasPrefix(name, "o3"), strings.HasPrefix(name, "o4"):
		return "openai"
	case strings.HasPrefix(name, "deepseek-"):
		return "deepseek"
	default:
		return "openai"
	}
}

func (r *Registry) List() []ModelInfo {
	var out []ModelInfo
	for _, p := range r.providers {
		prefix := p.ID
		for _, model := range p.Models {
			if model.Kind != "" && model.Kind != "llm" {
				continue
			}
			out = append(out, ModelInfo{
				ID:       prefix + "/" + model.ID,
				Object:   "model",
				OwnedBy:  p.ID,
				Provider: p.ID,
			})
		}
	}
	return out
}
