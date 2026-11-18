package laraveltest

// Tick runs the application's tick named name once, as the server would,
// and returns its error:
//
//	if err := client.Tick("flush-view-counts"); err != nil {
//		t.Fatal(err)
//	}
//
// The tick runs with [Client.Context], so with [RefreshDatabase] its
// queries run in the client's transaction. The test fails when the
// application has no tick named name.
func (c *Client) Tick(name string) error {
	c.t.Helper()

	for _, tick := range c.app.Ticks() {
		if tick.Name == name {
			return tick.Run(c.Context())
		}
	}
	c.t.Fatalf("laraveltest: the application has no tick named %q", name)

	return nil
}
