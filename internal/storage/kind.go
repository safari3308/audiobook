package storage

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Env holds server-wide settings passed to a driver's Open function.
// Values here come from Hosting's own configuration, never from per-Storage rows in app.db.
type Env struct {
	// StorageRoot is the confined root directory under which folder Storages live.
	StorageRoot string
}

// Config maps field names declared by a Kind to their string values.
type Config map[string]string

// Field describes one configuration field declared by a Storage Kind.
// Validation, secret handling, and the Admin form are driven solely by these declarations.
type Field struct {
	Name            string `json:"name"`
	Label           string `json:"label"`
	Required        bool   `json:"required"`
	Secret          bool   `json:"secret"`
	ClearsSecrets   bool   `json:"clearsSecrets,omitempty"`
	ChangesLocation bool   `json:"changesLocation,omitempty"`
}

// Kind describes a registered Storage driver kind.
type Kind struct {
	ID     string                                    `json:"id"`
	Fields []Field                                   `json:"fields"`
	Open   func(cfg Config, env Env) (Driver, error) `json:"-"`
}

// HasSecrets reports whether k declares at least one secret field.
func (k Kind) HasSecrets() bool {
	for _, f := range k.Fields {
		if f.Secret {
			return true
		}
	}
	return false
}

// Field looks up a field declaration by name.
func (k Kind) Field(name string) (Field, bool) {
	for _, f := range k.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// Validate checks that cfg contains no unknown fields and provides every required field.
// Non-secret fields are checked after trimming whitespace; secret fields are checked as-is.
func (k Kind) Validate(cfg Config) error {
	known := make(map[string]Field, len(k.Fields))
	for _, f := range k.Fields {
		known[f.Name] = f
	}
	for name := range cfg {
		if _, ok := known[name]; !ok {
			return fmt.Errorf("storage kind %q: unknown field %q", k.ID, name)
		}
	}
	for _, f := range k.Fields {
		if !f.Required {
			continue
		}
		v := cfg[f.Name]
		if (!f.Secret && strings.TrimSpace(v) == "") || (f.Secret && v == "") {
			return fmt.Errorf("storage kind %q: field %q is required", k.ID, f.Name)
		}
	}
	return nil
}

func (k Kind) clone() Kind {
	cp := k
	cp.Fields = slices.Clone(k.Fields)
	return cp
}

type registry struct {
	mu    sync.RWMutex
	kinds map[string]Kind
}

func newRegistry() *registry {
	return &registry{kinds: map[string]Kind{}}
}

func (r *registry) register(k Kind) {
	if strings.TrimSpace(k.ID) == "" {
		panic("storage: kind ID must not be empty")
	}
	if k.Open == nil {
		panic(fmt.Sprintf("storage: kind %q must provide Open", k.ID))
	}
	seen := make(map[string]bool, len(k.Fields))
	for _, f := range k.Fields {
		if strings.TrimSpace(f.Name) == "" {
			panic(fmt.Sprintf("storage: kind %q has a field with an empty name", k.ID))
		}
		if seen[f.Name] {
			panic(fmt.Sprintf("storage: kind %q declares duplicate field %q", k.ID, f.Name))
		}
		seen[f.Name] = true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.kinds[k.ID]; exists {
		panic(fmt.Sprintf("storage: kind %q is already registered", k.ID))
	}
	r.kinds[k.ID] = k.clone()
}

func (r *registry) lookup(id string) (Kind, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	k, ok := r.kinds[id]
	if !ok {
		return Kind{}, false
	}
	return k.clone(), true
}

func (r *registry) list() []Kind {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Kind, 0, len(r.kinds))
	for _, k := range r.kinds {
		out = append(out, k.clone())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (r *registry) open(id string, cfg Config, env Env) (Driver, error) {
	k, ok := r.lookup(id)
	if !ok {
		return nil, fmt.Errorf("unknown storage kind %q", id)
	}
	if err := k.Validate(cfg); err != nil {
		return nil, err
	}
	return k.Open(cfg, env)
}

var defaultRegistry = newRegistry()

// Register registers a Storage kind. It panics on invalid or duplicate declarations.
func Register(k Kind) { defaultRegistry.register(k) }

// Lookup returns a copy of the registered Kind with the given id.
func Lookup(id string) (Kind, bool) { return defaultRegistry.lookup(id) }

// Kinds returns copies of all registered Storage kinds, sorted by ID.
func Kinds() []Kind { return defaultRegistry.list() }

// Open validates cfg against the registered kind id and calls its Open function.
func Open(id string, cfg Config, env Env) (Driver, error) {
	return defaultRegistry.open(id, cfg, env)
}
