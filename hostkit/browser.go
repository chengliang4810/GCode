package hostkit

func (c *Client) BrowserTabs(sessionID string) (string, error) {
	data, err := c.client.BrowserTabs(c.ctx, sessionID)
	return string(data), err
}

func (c *Client) BrowserOpen(sessionID, tabID, address string) (string, error) {
	data, err := c.client.BrowserOpen(c.ctx, sessionID, tabID, address)
	return string(data), err
}

func (c *Client) BrowserNavigate(sessionID, tabID, action string) (string, error) {
	data, err := c.client.BrowserNavigate(c.ctx, sessionID, tabID, action)
	return string(data), err
}

func (c *Client) BrowserInput(sessionID, tabID, inputJSON string) (string, error) {
	data, err := c.client.BrowserInput(c.ctx, sessionID, tabID, inputJSON)
	return string(data), err
}

// BrowserFrame.Data is empty when the viewer already displays this tag.
type BrowserFrame struct {
	Tag  string
	Data []byte
}

func (c *Client) BrowserFrame(sessionID, tabID, previous string) (*BrowserFrame, error) {
	frame, err := c.client.BrowserFrame(c.ctx, sessionID, tabID, previous)
	if err != nil {
		return nil, err
	}
	return &BrowserFrame{Tag: frame.Tag, Data: frame.Data}, nil
}
