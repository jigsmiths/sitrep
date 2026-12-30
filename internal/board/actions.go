package board

import (
	"context"
	"fmt"

	"github.com/jigsmiths/sitrep/internal/connector"
	"github.com/jigsmiths/sitrep/internal/source"
)

func (b Board) Threads(ctx context.Context, r source.Review) ([]source.Discussion, error) {
	c, err := b.connectionOf(r)
	if err != nil {
		return nil, err
	}
	return connector.Threads(ctx, c, r)
}

func (b Board) Diff(ctx context.Context, r source.Review) (string, error) {
	c, err := b.connectionOf(r)
	if err != nil {
		return "", err
	}
	return connector.Diff(ctx, c, r)
}

func (b Board) EnableAutoMerge(ctx context.Context, r source.Review) error {
	c, err := b.connectionOf(r)
	if err != nil {
		return err
	}
	return connector.EnableAutoMerge(ctx, c, r)
}

func (b Board) connectionOf(r source.Review) (connector.Connection, error) {
	for _, c := range b.Connections {
		if c.Name == r.Connection {
			return c, nil
		}
	}
	return connector.Connection{}, fmt.Errorf("%s came from the connection %q, which is not open: this is a bug in sitrep, please report it", r.Key, r.Connection)
}
