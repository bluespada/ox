package protocol

// AddUsage returns the sum of two usage records. Cost is summed when either
// side carries a price.
func AddUsage(a, b Usage) Usage {
	out := Usage{
		Input:        a.Input + b.Input,
		Output:       a.Output + b.Output,
		CacheRead:    a.CacheRead + b.CacheRead,
		CacheWrite:   a.CacheWrite + b.CacheWrite,
		TotalTokens:  a.TotalTokens + b.TotalTokens,
		Reasoning:    sumIntPtr(a.Reasoning, b.Reasoning),
		CacheWrite1h: sumIntPtr(a.CacheWrite1h, b.CacheWrite1h),
	}
	switch {
	case a.Cost != nil && b.Cost != nil:
		out.Cost = &Cost{
			Input:        a.Cost.Input + b.Cost.Input,
			Output:       a.Cost.Output + b.Cost.Output,
			CacheRead:    a.Cost.CacheRead + b.Cost.CacheRead,
			Total:        a.Cost.Total + b.Cost.Total,
			FromProvider: a.Cost.FromProvider && b.Cost.FromProvider,
		}
	case a.Cost != nil:
		c := *a.Cost
		out.Cost = &c
	case b.Cost != nil:
		c := *b.Cost
		out.Cost = &c
	}
	return out
}

func sumIntPtr(a, b *int) *int {
	if a == nil && b == nil {
		return nil
	}
	var total int
	if a != nil {
		total += *a
	}
	if b != nil {
		total += *b
	}
	return &total
}
