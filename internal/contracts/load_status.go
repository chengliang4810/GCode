package contracts

type LoadStatus string

const (
	LoadReady   LoadStatus = "ready"
	LoadLoading LoadStatus = "loading"
	LoadError   LoadStatus = "error"
)
