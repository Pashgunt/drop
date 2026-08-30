package app

import (
	"testing"

	"github.com/hashicorp/mdns"
)

func TestSenderName(t *testing.T) {
	cases := []struct {
		name string
		in   mdns.ServiceEntry
		want string
	}{
		{
			name: "mDNS style with timestamp suffix",
			in:   mdns.ServiceEntry{Name: "laptop-1700000000._ldrop._udp.local.", Host: "host.local."},
			want: "laptop",
		},
		{
			name: "no suffix — plain instance",
			in:   mdns.ServiceEntry{Name: "phone._ldrop._udp.local.", Host: "h"},
			want: "phone",
		},
		{
			name: "no dot fallback",
			in:   mdns.ServiceEntry{Name: "raw-name-12345", Host: "h"},
			want: "raw-name",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := senderName(&c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
