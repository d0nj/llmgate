package combo

import "sync/atomic"

type Config struct {
	MinQuality       float64  `json:"minQuality,omitempty"`
	MaxBlendedPrice  float64  `json:"maxBlendedPrice,omitempty"`
	MinContextWindow int      `json:"minContextWindow,omitempty"`
	Capabilities     []string `json:"capabilities,omitempty"`
	SortBy           string   `json:"sortBy,omitempty"`
	SortDesc         bool     `json:"sortDesc,omitempty"`
}

type Combo struct {
	Strategy string   `json:"strategy"`
	Models   []string `json:"models"`
	Config   Config   `json:"config"`
}

func (c Combo) Order(cursor *uint64) []string {
	if len(c.Models) == 0 {
		return nil
	}
	switch c.Strategy {
	case "round-robin":
		offset := atomic.AddUint64(cursor, 1) - 1
		rotated := make([]string, len(c.Models))
		for i := range c.Models {
			rotated[i] = c.Models[(int(offset)+i)%len(c.Models)]
		}
		return rotated
	default:
		return c.Models
	}
}
