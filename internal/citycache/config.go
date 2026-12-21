package citycache

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
)

// File describes a single frozen test generation. Passwords are only passed
// via environment. No file means no cache connections or background probes.
type File struct {
	Binding
	Address string
	Fast    bool
	DriftMS int
}

func Load(path, password string, admin bool) (File, *Client, error) {
	var f File
	file, err := os.Open(path)
	if err != nil {
		return f, nil, err
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	dec.DisallowUnknownFields()
	if dec.Decode(&f) != nil || dec.Decode(new(any)) != io.EOF || f.DriftMS < 1 || f.DriftMS > 100 {
		return f, nil, errors.New("invalid city cache configuration")
	}
	host, port, err := net.SplitHostPort(f.Address)
	if err != nil || !net.ParseIP(host).IsLoopback() || port == "6379" {
		return f, nil, ErrGuard
	}
	c, err := New(f.Binding, f.Address, password, admin)
	return f, c, err
}
