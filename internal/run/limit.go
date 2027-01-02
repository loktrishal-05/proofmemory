package run

const Parallelism = 4

// MapLimit starts work in ordered batches, with a barrier between batches.
func MapLimit[T, R any](items []T, work func(T) (R, error)) ([]R, error) {
	results := make([]R, len(items))
	for start := 0; start < len(items); start += Parallelism {
		end := min(start+Parallelism, len(items))
		done := make(chan error, end-start)
		for i := start; i < end; i++ {
			go func() {
				var err error
				results[i], err = work(items[i])
				done <- err
			}()
		}
		var firstErr error
		for i := start; i < end; i++ {
			if err := <-done; firstErr == nil {
				firstErr = err
			}
		}
		if firstErr != nil {
			return nil, firstErr
		}
	}
	return results, nil
}
