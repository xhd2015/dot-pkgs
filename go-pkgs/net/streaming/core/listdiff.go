package core

// DiffByID compares two ordered lists keyed by stable ID.
//
// Upserts are returned in next order (rows that are new or for which same
// reports a change), removals are returned in prev order, and order contains
// every ID from next. The returned slices are nil when empty, except order,
// which is always non-nil so JSON encodes an empty list as [] rather than null.
func DiffByID[T any, K comparable](
	prev, next []T,
	id func(T) K,
	same func(a, b T) bool,
) (upserts []T, removals []K, order []K) {
	prevByID := make(map[K]T, len(prev))
	for _, row := range prev {
		prevByID[id(row)] = row
	}
	nextSeen := make(map[K]bool, len(next))
	order = make([]K, 0, len(next))
	for _, row := range next {
		key := id(row)
		nextSeen[key] = true
		order = append(order, key)
		old, ok := prevByID[key]
		if !ok || !same(old, row) {
			upserts = append(upserts, row)
		}
	}
	for _, row := range prev {
		key := id(row)
		if !nextSeen[key] {
			removals = append(removals, key)
		}
	}
	return upserts, removals, order
}
