package strategy

import "sort"

var registry = map[string]func() Strategy{}

func Register(name string, ctor func() Strategy) {
	registry[name] = ctor
}

func Get(name string) (Strategy, bool) {
	ctor, ok := registry[name]
	if !ok {
		return nil, false
	}
	return ctor(), true
}

func List() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func init() {
	Register("maker", func() Strategy { return NewMaker() })
}
