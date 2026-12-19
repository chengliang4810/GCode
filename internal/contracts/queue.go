package contracts

const (
	DeliveryFollowUp = "follow-up"
	DeliverySteer    = "steer"
)

func (g GeneralSettings) ActiveDelivery() string {
	if g.ActiveTurnSendBehavior == DeliveryFollowUp {
		return DeliveryFollowUp
	}
	return DeliverySteer
}

func (message QueuedMessage) Internal() bool {
	return message.Source == "subagent" || message.Source == "background" || message.Source == "hook"
}

func (message QueuedMessage) Steering() bool {
	return message.Delivery == DeliverySteer || message.Internal()
}
