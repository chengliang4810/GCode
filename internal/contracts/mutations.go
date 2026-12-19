package contracts

import "context"

type Mutations interface {
	ConversationMutations
	WorkspaceMutations
	ConfigurationMutations
}

type Operation interface {
	Apply(context.Context, Mutations) error
	Freeze() Operation
}

type SessionOperation interface {
	Operation
	TargetSessionID() string
}

func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
