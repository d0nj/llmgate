package gateway

import (
	"time"

	"llmgate/internal/provider"
)

const (
	maxRouteCooldown       = 5 * time.Minute
	maxRouteHealthKeyBytes = 256
	maxRouteHealthEntries  = 4096
	routeHealthIdleTTL     = 10 * time.Minute
)

type routeHealth struct {
	failures  int
	openUntil time.Time
	openFor   time.Duration
	probing   bool
	lastSeen  time.Time
}

func routeHealthKey(route *provider.Route) string {
	if route == nil || route.Provider == nil {
		return ""
	}
	return route.Provider.ID + "\x00" + route.UpstreamID
}

func configuredRouteModel(route *provider.Route) bool {
	if route == nil || route.Provider == nil || route.Model == nil {
		return false
	}
	for _, model := range route.Provider.Models {
		if model.ID == route.Model.ID {
			return true
		}
	}
	return false
}

func (g *Gateway) filterHealthyRoutes(routes []*provider.Route) []*provider.Route {
	if len(routes) == 0 {
		return routes
	}
	now := time.Now()
	g.healthMu.Lock()
	defer g.healthMu.Unlock()

	allowed := make([]*provider.Route, 0, len(routes))
	for _, route := range routes {
		health := g.health[routeHealthKey(route)]
		if health == nil || health.openUntil.IsZero() {
			allowed = append(allowed, route)
			continue
		}
		if now.Before(health.openUntil) || health.probing {
			continue
		}
		allowed = append(allowed, route)
	}
	if len(allowed) == 0 {
		return routes
	}
	return allowed
}

func (g *Gateway) claimRoute(route *provider.Route) bool {
	if g == nil || route == nil {
		return true
	}
	now := time.Now()
	g.healthMu.Lock()
	defer g.healthMu.Unlock()

	health := g.health[routeHealthKey(route)]
	if health == nil {
		return true
	}
	health.lastSeen = now
	if health.openUntil.IsZero() {
		return true
	}
	if now.Before(health.openUntil) || health.probing {
		return false
	}
	health.probing = true
	return true
}

func (g *Gateway) routeOpen(route *provider.Route) bool {
	if g == nil || route == nil {
		return false
	}
	now := time.Now()
	g.healthMu.Lock()
	defer g.healthMu.Unlock()
	health := g.health[routeHealthKey(route)]
	if health == nil {
		return false
	}
	return health.openUntil.After(now) || health.probing
}

func (g *Gateway) clearProbe(route *provider.Route) {
	if g == nil || route == nil {
		return
	}
	g.healthMu.Lock()
	defer g.healthMu.Unlock()
	if health := g.health[routeHealthKey(route)]; health != nil {
		health.probing = false
	}
}

func (g *Gateway) succeedRoute(route *provider.Route) {
	if g == nil || route == nil {
		return
	}
	g.healthMu.Lock()
	defer g.healthMu.Unlock()
	delete(g.health, routeHealthKey(route))
}

func (g *Gateway) failRoute(route *provider.Route, cooldown time.Duration) {
	if g == nil || route == nil {
		return
	}
	key := routeHealthKey(route)
	if len(key) > maxRouteHealthKeyBytes || !configuredRouteModel(route) {
		return
	}
	if cooldown <= 0 {
		cooldown = cooldownRoute
	}
	now := time.Now()
	g.healthMu.Lock()
	defer g.healthMu.Unlock()

	health := g.health[key]
	if health == nil {
		if !g.makeRouteHealthRoom(now) {
			return
		}
		health = &routeHealth{}
		g.health[key] = health
	}
	health.lastSeen = now
	if health.openUntil.IsZero() {
		health.failures++
		if health.failures < 3 {
			return
		}
		health.openFor = cooldown
		health.openUntil = now.Add(health.openFor)
		return
	}
	health.probing = false
	health.openFor *= 2
	if health.openFor < cooldown {
		health.openFor = cooldown
	}
	if health.openFor > maxRouteCooldown {
		health.openFor = maxRouteCooldown
	}
	health.openUntil = now.Add(health.openFor)
}

func (g *Gateway) makeRouteHealthRoom(now time.Time) bool {
	for key, health := range g.health {
		if !health.probing && now.Sub(health.lastSeen) > routeHealthIdleTTL {
			delete(g.health, key)
		}
	}
	return len(g.health) < maxRouteHealthEntries
}

func (g *Gateway) routeHealthSnapshot() map[string]routeHealth {
	g.healthMu.Lock()
	defer g.healthMu.Unlock()
	out := make(map[string]routeHealth, len(g.health))
	for key, value := range g.health {
		out[key] = *value
	}
	return out
}
