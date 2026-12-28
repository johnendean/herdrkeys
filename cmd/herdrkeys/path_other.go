//go:build !windows

package main

import "errors"

const managesPath = false

func addToUserPath(string) error      { return errors.ErrUnsupported }
func removeFromUserPath(string) error { return errors.ErrUnsupported }
