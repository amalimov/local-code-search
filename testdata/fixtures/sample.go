// Package example is a test fixture for chunker unit tests.
// It intentionally contains one of each supported declaration kind.
package example

import "fmt"

// DefaultTimeout is a sentinel constant.
const DefaultTimeout = 30

var globalState = "running"

// Config holds configuration.
type Config struct {
	Name    string
	Timeout int
}

// Runner is an interface for running things.
type Runner interface {
	Run() error
	Stop() error
}

// NewConfig creates a Config with defaults.
func NewConfig(name string) *Config {
	return &Config{Name: name, Timeout: DefaultTimeout}
}

// Service wraps a Config.
type Service struct {
	cfg *Config
}

// Run starts the service.
// It returns an error if something goes wrong.
func (s *Service) Run() error {
	fmt.Println("running", s.cfg.Name)
	return nil
}

// Stop halts the service.
func (s *Service) Stop() error {
	return nil
}
