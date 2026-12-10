package httpclient

import (
	"context"

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/service/provider"
)

// AirAsiaClient calls the AirAsia search API.
type AirAsiaClient struct {
	c *Client
}

var _ provider.AirAsiaClient = (*AirAsiaClient)(nil)

// NewAirAsiaClient creates the AirAsia client.
func NewAirAsiaClient(cfg config.ProviderConfig) *AirAsiaClient {
	return &AirAsiaClient{c: NewClient(provider.NameAirAsia, cfg)}
}

// SearchFlights calls the API and decodes its response.
func (x *AirAsiaClient) SearchFlights(ctx context.Context, req provider.SearchRequest) (*provider.AirAsiaSearchResponse, error) {
	body, err := x.c.fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	var resp provider.AirAsiaSearchResponse
	if err := x.c.decode(body, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "ok" {
		return nil, x.c.fail("unsuccessful response: status %q", resp.Status)
	}
	return &resp, nil
}
