// Package config reads settings from the environment and stops the start on a value it cannot read.
package config

import (
	"log"
	"os"
	"strconv"
	"time"
)

func String(name, fallback string) string {
	if v, ok := os.LookupEnv(name); ok {
		return v
	}
	return fallback
}

func Int(name string, fallback int) int { return parse(name, fallback, strconv.Atoi) }

func Bool(name string, fallback bool) bool { return parse(name, fallback, strconv.ParseBool) }

func Duration(name string, fallback time.Duration) time.Duration {
	return parse(name, fallback, time.ParseDuration)
}

func parse[T any](name string, fallback T, read func(string) (T, error)) T {
	raw, ok := os.LookupEnv(name)
	if !ok {
		return fallback
	}
	v, err := read(raw)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	return v
}
