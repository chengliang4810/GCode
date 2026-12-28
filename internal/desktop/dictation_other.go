//go:build !windows || (!amd64 && !arm64)

package desktop

func (a *App) dictationButton(p composerSurfaceProps, prompt *promptEditor) {}
