package combo

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func TestOrderEmpty(t *testing.T) {
	for _, strategy := range []string{"", "fallback", "round-robin", "unknown"} {
		c := Combo{Strategy: strategy}
		if got := c.Order(new(uint64)); got != nil {
			t.Errorf("%q: got %v, want nil", strategy, got)
		}
	}
}

func TestOrderFallback(t *testing.T) {
	models := []string{"a", "b", "c"}
	for _, strategy := range []string{"", "fallback", "other"} {
		c := Combo{Strategy: strategy, Models: models}
		if got := c.Order(nil); !reflect.DeepEqual(got, models) {
			t.Errorf("%q: got %v, want %v", strategy, got, models)
		}
	}
}

func TestOrderRoundRobin(t *testing.T) {
	c := Combo{Strategy: "round-robin", Models: []string{"a", "b", "c"}}
	var cursor uint64
	want := [][]string{
		{"a", "b", "c"},
		{"b", "c", "a"},
		{"c", "a", "b"},
		{"a", "b", "c"},
		{"b", "c", "a"},
	}
	for i, expected := range want {
		if got := c.Order(&cursor); !reflect.DeepEqual(got, expected) {
			t.Errorf("call %d = %v, want %v", i, got, expected)
		}
	}
	if !reflect.DeepEqual(c.Models, []string{"a", "b", "c"}) {
		t.Errorf("Order mutated Models: %v", c.Models)
	}
}

func TestOrderRoundRobinConcurrent(t *testing.T) {
	c := Combo{Strategy: "round-robin", Models: []string{"a", "b", "c", "d"}}
	var cursor uint64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := c.Order(&cursor); len(got) != 4 {
				t.Errorf("got %v", got)
			}
		}()
	}
	wg.Wait()
	if got := atomic.LoadUint64(&cursor); got != 100 {
		t.Errorf("cursor = %d, want 100", got)
	}
}
