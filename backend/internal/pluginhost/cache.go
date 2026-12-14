package pluginhost

import (
	"sync"
	"time"

	"github.com/swingstate/oarfish/backend/internal/clock"
	"github.com/swingstate/oarfish/backend/internal/plugin/contract"
)

// The minimum ages of a cached answer (ADR 0015 P7): a view or provider
// answer younger than this is served from memory, and requests for the same
// key while one is in flight wait for it (coalescing). A plugin is asked only
// when a person looks at a page; nothing reads in the background.
// The values are table C-7's.
var (
	MinAgePage     = contract.Limits.MinAgePage
	MinAgeSection  = contract.Limits.MinAgeSection
	MinAgeCard     = contract.Limits.MinAgeCard
	MinAgeProvider = contract.Limits.MinAgeSection
)

// minAge is the minimum age of an answer at a point.
func minAge(point string) time.Duration {
	switch point {
	case "dashboard.card":
		return MinAgeCard
	case "section", "settings.section":
		return MinAgeSection
	case "provider":
		return MinAgeProvider
	}
	return MinAgePage
}

type cache struct {
	clk     clock.Clock
	mu      sync.Mutex
	entries map[string]*entry
	flights map[string]*flight
	gen     map[string]int // per plugin: an answer of an older generation is not stored
}

type entry struct {
	plugin string
	at     time.Time
	val    any
}

type flight struct {
	done chan struct{}
	res  cached
}

// cached is one answer and its time. Stale is set when the plugin could not
// answer now and an older answer is served (cards, CardStaleAfter).
type cached struct {
	Val   any
	At    time.Time
	Stale bool
	Err   error
}

func newCache(clk clock.Clock) *cache {
	return &cache{clk: clk, entries: map[string]*entry{}, flights: map[string]*flight{}, gen: map[string]int{}}
}

// get answers key from memory when it is younger than age, waits for a
// request in flight, or runs load. When load fails and keepFor is not zero,
// an answer younger than keepFor is served as stale.
func (c *cache) get(plugin, key string, age, keepFor time.Duration, load func() (any, error)) cached {
	c.mu.Lock()
	now := c.clk.Now()
	if e := c.entries[key]; e != nil && now.Sub(e.at) < age {
		c.mu.Unlock()
		return cached{Val: e.val, At: e.at}
	}
	if f := c.flights[key]; f != nil {
		c.mu.Unlock()
		<-f.done
		return f.res
	}
	f := &flight{done: make(chan struct{})}
	c.flights[key] = f
	gen := c.gen[plugin]
	c.mu.Unlock()

	val, err := load()

	c.mu.Lock()
	now = c.clk.Now()
	delete(c.flights, key)
	switch {
	case err == nil:
		if c.gen[plugin] == gen {
			c.entries[key] = &entry{plugin: plugin, at: now, val: val}
		}
		f.res = cached{Val: val, At: now}
	default:
		f.res = cached{Err: err}
		if e := c.entries[key]; e != nil && keepFor > 0 && now.Sub(e.at) < keepFor {
			f.res = cached{Val: e.val, At: e.at, Stale: true}
		}
	}
	c.mu.Unlock()
	close(f.done)
	return f.res
}

// dropPlugin forgets every answer of a plugin (after an action, a failure, a
// change of its state).
func (c *cache) dropPlugin(plugin string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen[plugin]++
	for k, e := range c.entries {
		if e.plugin == plugin {
			delete(c.entries, k)
		}
	}
}
