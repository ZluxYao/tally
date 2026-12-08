//go:build !darwin

package desktopchat

func permitted(bool) bool       { return false }
func sample(Client) observation { return observation{} }
func inspect(Client) string     { return "" }
