// Package sdk defines versioned payloads for event and action tools.
package sdk

const Version = "0.1"

type Manifest struct {
	Protocol     string   `json:"protocol"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Source       string   `json:"source"`
	Capabilities []string `json:"capabilities"`
}
type Event struct {
	Source       string            `json:"source"`
	ID           string            `json:"id"`
	Time         string            `json:"time"`
	Conversation string            `json:"conversation"`
	Correlation  string            `json:"correlation"`
	Kind         string            `json:"kind"`
	Origin       string            `json:"origin"`
	Data         map[string]string `json:"data"`
}
type Page struct {
	Protocol string `json:"protocol"`
	Next     string `json:"next"`
	Event    *Event `json:"event"`
}
type Action struct {
	Protocol    string            `json:"protocol"`
	Key         string            `json:"key"`
	Capability  string            `json:"capability"`
	Correlation string            `json:"correlation"`
	Input       map[string]string `json:"input"`
}
type Receipt struct {
	Protocol string            `json:"protocol"`
	Key      string            `json:"key"`
	Status   string            `json:"status"`
	Output   map[string]string `json:"output"`
	Reason   string            `json:"reason"`
}
type Plugin interface {
	Manifest() Manifest
	Next(cursor string) (Page, error)
	Apply(Action) (Receipt, error)
	Lookup(key string) (Receipt, error)
}
