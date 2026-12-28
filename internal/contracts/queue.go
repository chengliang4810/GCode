package contracts

const (
	DeliveryFollowUp     = "follow-up"
	DeliverySteer        = "steer"
	QueueCoordinator     = "coordinator"
	QueueSubagentMessage = "subagent_message"
)

func (g GeneralSettings) ActiveDelivery(choice string) string {
	if choice == DeliverySteer || choice == DeliveryFollowUp {
		return choice
	}
	if g.ActiveTurnSendBehavior == DeliveryFollowUp {
		return DeliveryFollowUp
	}
	return DeliverySteer
}

func (message QueuedMessage) Internal() bool {
	switch message.Source {
	case "subagent", "background", "hook", QueueCoordinator, QueueSubagentMessage:
		return true
	}
	return false
}

func (message QueuedMessage) Steering() bool {
	return message.Delivery == DeliverySteer || message.Internal()
}
