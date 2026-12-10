package httpclient

import (
	"context"

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/service/provider"
)

// BatikClient calls the Batik Air search API.
type BatikClient struct {
	c *Client
}

var _ provider.BatikClient = (*BatikClient)(nil)

// NewBatikClient creates the Batik Air client.
func NewBatikClient(cfg config.ProviderConfig) *BatikClient {
	return &BatikClient{c: NewClient(provider.NameBatikAir, cfg)}
}

// SearchFlights calls the API and decodes its response.
func (x *BatikClient) SearchFlights(ctx context.Context, req provider.SearchRequest) (*provider.BatikSearchResponse, error) {
	body, err := x.c.fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	var resp provider.BatikSearchResponse
	if err := x.c.decode(body, &resp); err != nil {
		return nil, err
	}
	if resp.Code != 200 {
		return nil, x.c.fail("unsuccessful response: code %d: %s", resp.Code, resp.Message)
	}
	return &resp, nil
}
