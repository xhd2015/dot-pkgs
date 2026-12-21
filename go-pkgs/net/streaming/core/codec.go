package core

// Codec turns two consecutive complete documents into a patch the client
// channel codec can apply. The framework knows nothing about document fields.
type Codec interface {
	Diff(prev, next []byte) ([]byte, error)
}
