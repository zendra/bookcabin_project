package httpclient

import (
	"context"

	"github.com/zendra/bookcabin_project/config"
	"github.com/zendra/bookcabin_project/service/provider"
)

// GarudaClient calls the Garuda Indonesia search API.
type GarudaClient struct {
	c *Client
}

var _ provider.GarudaClient = (*GarudaClient)(nil)

// NewGarudaClient creates the Garuda Indonesia client.
func NewGarudaClient(cfg config.ProviderConfig) *GarudaClient {
	return &GarudaClient{c: NewClient(provider.NameGarudaIndonesia, cfg)}
}

// SearchFlights calls the API and decodes its response.
func (x *GarudaClient) SearchFlights(ctx context.Context, req provider.SearchRequest) (*provider.GarudaSearchResponse, error) {
	body, err := x.c.fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	var resp provider.GarudaSearchResponse
	if err := x.c.decode(body, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "success" {
		return nil, x.c.fail("unsuccessful response: status %q", resp.Status)
	}
	return &resp, nil
}
