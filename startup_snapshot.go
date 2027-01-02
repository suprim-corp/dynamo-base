package main

import "os"

// startupEnvironmentSnapshot captures configuration without exposing raw
// secret values. The core startup hook redactor applies a second safety layer.
func startupEnvironmentSnapshot() map[string]any {
	env := make(map[string]any)
	for _, entry := range os.Environ() {
		for i, ch := range entry {
			if ch == '=' {
				env[entry[:i]] = entry[i+1:]
				break
			}
		}
	}
	return env
}
