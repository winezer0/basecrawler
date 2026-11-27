package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/winezer0/basecrawler"
)

type discoveryOutput struct {
	file *os.File
	enc  *json.Encoder
	err  error
}

func openDiscoveries(path, mainPath string) (*discoveryOutput, error) {
	if mainPath != "" {
		a, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		b, err := filepath.Abs(mainPath)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(a, b) {
			return nil, fmt.Errorf("--discoveries must differ from the main output")
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &discoveryOutput{file: f, enc: json.NewEncoder(f)}, nil
}

// Called by the crawler's serialized discovery callback.
func (o *discoveryOutput) write(r basecrawler.Discovery) {
	if o.err == nil {
		o.err = o.enc.Encode(struct {
			basecrawler.Discovery
			Event string `json:"event"`
		}{r, "discovery"})
	}
}

func (o *discoveryOutput) close() error {
	err := o.file.Close()
	if o.err != nil {
		return o.err
	}
	return err
}
