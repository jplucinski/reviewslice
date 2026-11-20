package openrouter

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// File is the local OpenRouter token and model.
// An empty field is a missing value.
type File struct {
	APIKey string `json:"apiKey"`
	Model  string `json:"model"`
}

// Load reads openrouter.json. A missing file is an empty File and a nil error.
func Load(dir string) (File, error) {
	body, err := os.ReadFile(filepath.Join(dir, "openrouter.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return File{}, nil
		}
		return File{}, err
	}
	var file File
	if err := json.Unmarshal(body, &file); err != nil {
		return File{}, err
	}
	return file, nil
}

// replaceFile moves the temp file onto the destination.
// A failure leaves the destination in place. Tests replace this.
var replaceFile = replaceOS

// Save writes both fields and does not invent values the caller left empty.
// The destination is replaced in one step. A failed replace deletes only the temp file.
func Save(dir string, file File) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	body, err := json.Marshal(file)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "openrouter-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	final := filepath.Join(dir, "openrouter.json")
	return replaceFile(tmpName, final)
}

// Resolve picks each value from env when that env string is non-empty, otherwise from the file.
// It does not write the file.
func Resolve(envKey, envModel string, file File) (key, model string, keyFromEnv, modelFromEnv bool) {
	if envKey != "" {
		key, keyFromEnv = envKey, true
	} else {
		key = file.APIKey
	}
	if envModel != "" {
		model, modelFromEnv = envModel, true
	} else {
		model = file.Model
	}
	return key, model, keyFromEnv, modelFromEnv
}
