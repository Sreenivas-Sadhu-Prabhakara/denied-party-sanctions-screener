package screen

import (
	_ "embed"
	"time"
)

//go:embed demo.csv
var demoCSV []byte

// DemoList is a handful of invented names in the simple format, for trying
// the tool before any real list is downloaded. Every entry is fictional and
// says so; the demo list never counts as a screening on its own.
func DemoList(now time.Time) (*List, error) {
	l, _, err := Import(Demo, Demo.Label(), []File{{Name: "demo.csv", Data: demoCSV}}, now)
	return l, err
}
