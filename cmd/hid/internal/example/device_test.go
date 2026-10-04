package example

import "testing"

func TestActivateWindowByTitleAllowsEmptyTitle(t *testing.T) {
	t.Parallel()
	if err := ActivateWindowByTitle("  "); err != nil {
		t.Fatal(err)
	}
}
