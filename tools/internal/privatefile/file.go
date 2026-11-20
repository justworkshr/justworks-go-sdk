// Package privatefile writes build artifacts with access restricted to their owner.
package privatefile

import "os"

// WriteFile also restricts existing files, whose modes os.WriteFile would preserve.
func WriteFile(path string, data []byte) (err error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	if err = file.Chmod(0600); err != nil {
		return err
	}
	if err = file.Truncate(0); err != nil {
		return err
	}
	_, err = file.Write(data)
	return err
}
