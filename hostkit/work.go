package hostkit

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func (c *Client) EditBoard(input string) error {
	return submitWork(c, input, c.client.EditBoard)
}

func (c *Client) EditLegion(input string) error {
	return submitWork(c, input, c.client.EditLegion)
}

func (c *Client) EditMemory(input string) error {
	return submitWork(c, input, c.client.EditMemory)
}

func submitWork[T interface{ Validate() error }](c *Client, input string, send func(context.Context, T) error) error {
	if !json.Valid([]byte(input)) {
		return errors.New("invalid work request")
	}
	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.DisallowUnknownFields()
	var command T
	if err := decoder.Decode(&command); err != nil {
		return err
	}
	if err := command.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, 30*time.Second)
	defer cancel()
	return send(ctx, command)
}
