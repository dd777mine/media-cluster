package lan

import (
	"context"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	const port = 8399
	go Serve(ctx, port, "главный")
	time.Sleep(200 * time.Millisecond)
	l, err := Find(ctx, port, time.Second)
	if err != nil || len(l) != 1 || l[0].Name != "главный" {
		t.Fatalf("найдено %v, ошибка %v", l, err)
	}
	t.Log(l[0].Addr)
}
