//go:build !windows

package openrouter

import "os"

func replaceOS(tmp, final string) error {
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
