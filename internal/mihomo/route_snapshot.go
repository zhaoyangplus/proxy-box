package mihomo

import "context"

// RouteChoice reports the selector and its current leaf, without any node
// credentials. Provider nodes can be absent from /proxies but named by Now.
type RouteChoice struct {
	Selected string
	Leaf     string
}

// RouteSnapshot reads existing local controller state. No delay test or
// selector write is needed to explain the current choice.
func (c *Client) RouteSnapshot(ctx context.Context) (map[string]RouteChoice, error) {
	proxies, err := c.readSelectors(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]RouteChoice)
	for name, p := range proxies {
		if !isGroupType(p.Type) || p.Now == "" {
			continue
		}
		leaf, _ := resolveLeafNode(proxies, name, 8)
		out[name] = RouteChoice{Selected: p.Now, Leaf: leaf}
	}
	return out, nil
}
