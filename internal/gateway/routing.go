package gateway

import (
	"context"
	"sort"
	"strings"

	"llmgate/internal/combo"
	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func (g *Gateway) resolveCandidates(ctx context.Context, modelStr string, source types.Format) ([]*provider.Route, string, error) {
	registry, err := g.registryFor(ctx)
	if err != nil {
		return nil, "", err
	}
	aliases := g.aliases(ctx)

	if comboValue, ok := g.combos(ctx)[modelStr]; ok {
		strategy := normalizeStrategy(comboValue.Strategy)
		order := g.comboOrder(modelStr, comboValue)
		routes := make([]*provider.Route, 0, len(order))
		for _, member := range order {
			route, err := registry.Resolve(member, aliases, source)
			if err != nil {
				continue
			}
			routes = append(routes, route)
		}
		if len(routes) == 0 {
			return nil, strategy, errNoRoutes(modelStr)
		}
		switch strategy {
		case "cheapest", "quality", "fastest", "custom":
			routes = rankRoutes(routes, strategy, comboValue.Config)
			if len(routes) == 0 {
				return nil, strategy, errNoRoutes(modelStr)
			}
		}
		return routes, strategy, nil
	}

	route, err := registry.Resolve(modelStr, aliases, source)
	if err != nil {
		return nil, "", err
	}
	return []*provider.Route{route}, "direct", nil
}

func contextRoutes(routes []*provider.Route, promptEstimate int) []*provider.Route {
	if promptEstimate <= 0 || len(routes) <= 1 {
		return routes
	}
	fits := make([]*provider.Route, 0, len(routes))
	for _, route := range routes {
		if route.Model == nil || route.Model.ContextWindow <= 0 || promptEstimate <= route.Model.ContextWindow {
			fits = append(fits, route)
		}
	}
	if len(fits) == 0 {
		return routes
	}
	return fits
}

func normalizeStrategy(strategy string) string {
	switch strategy {
	case "", "fallback", "ordered":
		return "ordered"
	default:
		return strategy
	}
}

func rankRoutes(routes []*provider.Route, strategy string, config combo.Config) []*provider.Route {
	filtered := routes[:0]
	for _, route := range routes {
		model := route.Model
		if strategy == "custom" {
			if customMatch(model, config) {
				filtered = append(filtered, route)
			}
			continue
		}
		switch strategy {
		case "cheapest":
			if priceValue(model) > 0 {
				filtered = append(filtered, route)
			}
		case "quality":
			if qualityValue(model) > 0 {
				filtered = append(filtered, route)
			}
		case "fastest":
			if speedValue(model) > 0 {
				filtered = append(filtered, route)
			}
		default:
			filtered = append(filtered, route)
		}
	}
	routes = filtered
	if len(routes) == 0 {
		return nil
	}

	sort.SliceStable(routes, func(i, j int) bool {
		left, right := routes[i].Model, routes[j].Model
		switch strategy {
		case "cheapest":
			return priceValue(left) < priceValue(right)
		case "quality":
			return qualityValue(left) > qualityValue(right)
		case "fastest":
			return speedValue(left) > speedValue(right)
		case "custom":
			return customLess(left, right, config)
		}
		return false
	})
	return routes
}

func customMatch(model *provider.Model, config combo.Config) bool {
	if model == nil {
		return false
	}
	if config.MinQuality > 0 && qualityValue(model) < config.MinQuality {
		return false
	}
	if config.MaxBlendedPrice > 0 {
		price := priceValue(model)
		if price > config.MaxBlendedPrice {
			return false
		}
		if price == 0 {
			return false
		}
	}
	if config.MinContextWindow > 0 && (model.ContextWindow == 0 || model.ContextWindow < config.MinContextWindow) {
		return false
	}
	for _, capability := range config.Capabilities {
		if !hasCapability(model, capability) {
			return false
		}
	}
	switch config.SortBy {
	case "quality":
		return qualityValue(model) > 0
	case "speed":
		return speedValue(model) > 0
	case "price", "cost":
		return priceValue(model) > 0
	}
	return true
}

func customLess(left, right *provider.Model, config combo.Config) bool {
	switch config.SortBy {
	case "quality":
		return qualityValue(left) > qualityValue(right)
	case "speed":
		return speedValue(left) > speedValue(right)
	case "price", "cost":
		if config.SortDesc {
			return priceValue(left) > priceValue(right)
		}
		return priceValue(left) < priceValue(right)
	}
	return false
}

func priceValue(model *provider.Model) float64 {
	if model == nil {
		return 0
	}
	price := model.InputPrice + model.OutputPrice
	if price <= 0 {
		return 0
	}
	return price
}

func qualityValue(model *provider.Model) float64 {
	if model == nil {
		return 0
	}
	return model.IntelligenceIndex
}

func speedValue(model *provider.Model) float64 {
	if model == nil {
		return 0
	}
	return model.Speed
}

func hasCapability(model *provider.Model, capability string) bool {
	capability = strings.ToLower(strings.TrimSpace(capability))
	for _, existing := range model.Capabilities {
		if strings.ToLower(strings.TrimSpace(existing)) == capability {
			return true
		}
	}
	return false
}

func errNoRoutes(name string) error {
	return &routeError{message: "no model in \"" + name + "\" matched the routing constraints"}
}

type routeError struct {
	message string
}

func (e *routeError) Error() string {
	return e.message
}
