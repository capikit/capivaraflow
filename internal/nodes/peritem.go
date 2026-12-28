package nodes

import (
	"fmt"
	"sync"
	"time"

	"capivaraflow/internal/domain"
)

// PerItem runs f for every item of in with bounded concurrency while keeping
// the output order. Goroutines make slow APIs or SSH hosts run in parallel.
//
// When the step has continue_on_error, a failure stays on its own item: that
// item goes on as its input plus "error" (after the step's retries, made for
// that item alone), and the items that worked keep their results. Without
// it, the first failure fails the step, as before.
//
// Each item that f gives was made from the one it got (see From).
func PerItem(c Context, in []domain.Item, concurrency int, f func(i int, it domain.Item) ([]domain.Item, error)) ([]domain.Item, error) {
	if len(in) == 0 {
		in = []domain.Item{{}}
	}
	if concurrency < 1 {
		concurrency = 1
	}
	node := c.Node()
	keepGoing := node.ContinueOnFail
	// The engine retries the whole step when it fails; with keepGoing the
	// step does not fail, so the retries are made here, item by item.
	attempts := 1
	if keepGoing {
		attempts = min(node.RetryOnFail+1, 5)
	}
	ctx := c.Ctx()
	results := make([][]domain.Item, len(in))
	errs := make([]error, len(in))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for i, it := range in {
		sem <- struct{}{}
		// One at a time, the first failure stops the rest: they are not sent
		// by a step that has already failed.
		if concurrency == 1 && !keepGoing && i > 0 && errs[i-1] != nil {
			break
		}
		wg.Add(1)
		go func(i int, it domain.Item) {
			defer wg.Done()
			defer func() { <-sem }()
			for a := 0; a < attempts; a++ {
				if a > 0 {
					select {
					case <-time.After(time.Duration(a) * time.Second):
					case <-ctx.Done():
						return
					}
				}
				results[i], errs[i] = safeItem(f, i, it)
				if errs[i] == nil || ctx.Err() != nil {
					return
				}
			}
		}(i, it)
	}
	wg.Wait()
	// A stopped run is not an item's failure: the step stops.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []domain.Item
	for i := range in {
		if errs[i] != nil {
			if keepGoing {
				failed := domain.Item{}
				for k, v := range in[i] {
					failed[k] = v
				}
				failed["error"] = errs[i].Error()
				From(c, failed, in[i])
				out = append(out, failed)
				continue
			}
			if len(in) > 1 {
				return nil, fmt.Errorf("item %d: %w", i, errs[i])
			}
			return nil, errs[i]
		}
		for _, it := range results[i] {
			From(c, it, in[i])
		}
		out = append(out, results[i]...)
	}
	return out, nil
}

// safeItem runs f for one item. A panic in a goroutine would stop the whole
// server: it becomes that item's error instead.
func safeItem(f func(i int, it domain.Item) ([]domain.Item, error), i int, it domain.Item) (out []domain.Item, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("internal error: %v", r)
		}
	}()
	return f(i, it)
}
