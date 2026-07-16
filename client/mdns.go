package client

import (
	"context"
	"io"
	"ldrop/utils"
	"log"

	"github.com/hashicorp/mdns"
)

type MDNS struct {
	params *mdns.QueryParam
}

func NewMDNS(entriesCh chan<- *mdns.ServiceEntry) *MDNS {
	defaultParams := mdns.DefaultParams(utils.Service)
	defaultParams.Entries = entriesCh
	defaultParams.DisableIPv6 = true
	defaultParams.Logger = log.New(io.Discard, "", 0)

	return &MDNS{params: defaultParams}
}

func (m *MDNS) Query(ctx context.Context) {
	_ = mdns.QueryContext(ctx, m.params)
}
