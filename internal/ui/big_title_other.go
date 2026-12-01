//go:build !darwin

package ui

func renderBigTitleMaskLines(_ string, _, _ int) ([]string, bool) {
	return nil, false
}
