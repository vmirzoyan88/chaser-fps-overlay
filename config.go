package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type config struct {
	Hotkey  int    `json:"hotkey"`
	Corner  int    `json:"corner"`
	Size    int    `json:"size"`
	Opacity int    `json:"opacity"`
	Theme   string `json:"theme"`
	// The spot chosen with Free move: a screen point and the panel corner on it.
	FreeX   int `json:"free_x"`
	FreeY   int `json:"free_y"`
	FreePin int `json:"free_pin"`

	// nil means the standard layout, so older settings files keep their look.
	Show        []string `json:"show"`
	Graphs      []string `json:"graphs"`
	SimpleGraph string   `json:"simple_graph"`
	GraphStyle  int      `json:"graph_style"`
	GraphSpan   int      `json:"graph_seconds"`
	RecordKey   int      `json:"record_key"`
}

func configPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = "."
	}
	return filepath.Join(d, "Chaser", "config.json")
}

func parseConfig(b []byte, keys int) config {
	c := config{Size: 100, Opacity: 60}
	_ = json.Unmarshal(b, &c)
	if c.Hotkey < 0 || c.Hotkey >= keys {
		c.Hotkey = 0
	}
	if c.Corner < 0 || c.Corner > cornerFree {
		c.Corner = 0
	}
	c.Size = min(200, max(50, c.Size))
	c.Opacity = min(100, max(0, (c.Opacity+5)/10*10))
	c.FreePin &= 3
	c.Theme = themeByName(c.Theme).Name
	c.Show, c.Graphs = clean(c.Show, infoOptions), clean(c.Graphs, graphOptions)
	if !known(c.SimpleGraph, graphOptions) {
		c.SimpleGraph = "frametime"
	}
	if c.GraphStyle < 0 || c.GraphStyle >= len(graphStyles) {
		c.GraphStyle = 0
	}
	if c.GraphSpan != 30 && c.GraphSpan != 60 {
		c.GraphSpan = 12
	}
	if c.RecordKey < 0 || c.RecordKey >= recordKeyCount {
		c.RecordKey = 0
	}
	return c
}

const recordKeyCount = 5

func known(id string, all []option) bool {
	for _, o := range all {
		if o.ID == id {
			return true
		}
	}
	return false
}

func standard(all []option) []string {
	out := []string{}
	for _, o := range all {
		if o.std {
			out = append(out, o.ID)
		}
	}
	return out
}

func everything(all []option) []string {
	out := []string{}
	for _, o := range all {
		out = append(out, o.ID)
	}
	return out
}

func clean(ids []string, all []option) []string {
	if ids == nil {
		return standard(all)
	}
	out := []string{}
	for _, id := range ids {
		if known(id, all) {
			out = append(out, id)
		}
	}
	return out
}

func toggle(ids []string, id string) []string {
	out := []string{}
	for _, v := range ids {
		if v != id {
			out = append(out, v)
		}
	}
	if len(out) == len(ids) {
		out = append(out, id)
	}
	return out
}

func set(ids []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range ids {
		m[v] = true
	}
	return m
}

func (c config) look(moving bool) look {
	return look{theme: themeByName(c.Theme), opacity: float64(c.Opacity) / 100, moving: moving, show: set(c.Show),
		graphs: set(c.Graphs), simpleGraph: c.SimpleGraph, style: c.GraphStyle, span: c.GraphSpan}
}

func (c config) save() {
	b, _ := json.MarshalIndent(c, "", "  ")
	p := configPath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, b, 0o644)
}
