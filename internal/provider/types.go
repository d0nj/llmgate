package provider

import "llmgate/internal/types"

type Auth struct {
	Header string `json:"header"`
	Scheme string `json:"scheme"`
}

type Transport struct {
	Format  types.Format      `json:"format"`
	BaseURL string            `json:"baseUrl"`
	Headers map[string]string `json:"headers,omitempty"`
	Auth    *Auth             `json:"auth,omitempty"`
}

type Model struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	UpstreamID        string         `json:"upstreamId,omitempty"`
	Kind              string         `json:"kind"`
	TargetFormat      types.Format   `json:"targetFormat,omitempty"`
	SupportedFormats  []types.Format `json:"supportedFormats,omitempty"`
	Strip             []string       `json:"strip,omitempty"`
	ContextWindow     int            `json:"contextWindow,omitempty"`
	MaxOutputTokens   int            `json:"maxOutputTokens,omitempty"`
	Capabilities      []string       `json:"capabilities,omitempty"`
	InputPrice        float64        `json:"inputPrice,omitempty"`
	OutputPrice       float64        `json:"outputPrice,omitempty"`
	CachedInputPrice  float64        `json:"cachedInputPrice,omitempty"`
	IntelligenceIndex float64        `json:"intelligenceIndex,omitempty"`
	Speed             float64        `json:"speed,omitempty"`
	ManualOverride    bool           `json:"manualOverride,omitempty"`
}

type Provider struct {
	ID          string            `json:"id"`
	DisplayName string            `json:"displayName,omitempty"`
	Alias       string            `json:"alias"`
	Aliases     []string          `json:"aliases"`
	Category    string            `json:"category"`
	AuthType    string            `json:"authType"`
	BaseURL     string            `json:"baseUrl"`
	Format      types.Format      `json:"format"`
	Headers     map[string]string `json:"headers"`
	Auth        Auth              `json:"auth"`
	ForceStream bool              `json:"forceStream"`
	Models      []Model           `json:"models"`
	Transports  []Transport       `json:"transports,omitempty"`
}

type Route struct {
	Provider   *Provider
	Model      *Model
	UpstreamID string
	Target     types.Format
	Transport  *Transport
	Unlisted   bool
}

type ModelInfo struct {
	ID       string
	Object   string
	OwnedBy  string
	Provider string
}
