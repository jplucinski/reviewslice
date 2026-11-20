//go:build windows

package openrouter

import (
	"os"

	"golang.org/x/sys/windows"
)

func replaceOS(tmp, final string) error {
	from, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		os.Remove(tmp)
		return err
	}
	to, err := windows.UTF16PtrFromString(final)
	if err != nil {
		os.Remove(tmp)
		return err
	}
	err = windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
