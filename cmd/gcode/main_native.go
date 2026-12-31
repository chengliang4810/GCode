//go:build !e2e

package main

func main() {
	var dataDir string
	defer func() {
		if recovered := recover(); recovered != nil {
			reportStartupFailure(dataDir, recoveredError(recovered))
		}
	}()
	options, err := parseDesktopLaunch()
	dataDir = options.stateDir
	if err != nil {
		reportStartupFailure(dataDir, err)
		return
	}
	if err := runDesktop(options); err != nil {
		reportStartupFailure(dataDir, err)
	}
}
