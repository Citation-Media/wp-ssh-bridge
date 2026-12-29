//go:build !bloodfilter

package app

func newPseudonymizeFilter(spec pseudonymizeSpec, prefix string, dumps int) (*pseudonymizeFilter, error) {
	return newGoFilter(spec, prefix, dumps)
}
