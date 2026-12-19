package contracts

func (message QueuedMessage) Internal() bool {
	return message.Source == "subagent" || message.Source == "background" || message.Source == "hook"
}
func (message QueuedMessage) Steering() bool {
	return message.Delivery == "steer" || message.Internal()
}
