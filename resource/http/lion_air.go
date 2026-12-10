package httpclient

import (
	"context"

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/service/provider"
)

// LionClient calls the Lion Air search API.
type LionClient struct {
	c *Client
}

var _ provider.LionClient = (*LionClient)(nil)

// NewLionClient creates the Lion Air client.
func NewLionClient(cfg config.ProviderConfig) *LionClient {
	return &LionClient{c: NewClient(provider.NameLionAir, cfg)}
}

// SearchFlights calls the API and decodes its response.
func (x *LionClient) SearchFlights(ctx context.Context, req provider.SearchRequest) (*provider.LionSearchResponse, error) {
	body, err := x.c.fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	var resp provider.LionSearchResponse
	if err := x.c.decode(body, &resp); err != nil {
		return nil, err
	}
	if !resp.Success {
		return nil, x.c.fail("unsuccessful response: success is false")
	}
	return &resp, nil
}
