package toolrun

import "regexp"

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$`)

// ValidHost, aracın bildirdiği adresin yalın bir alan adı olduğunu söyler: port, yol
// ya da kullanıcı adı taşıyan değer tarayıcıya verilmez.
func ValidHost(a string) bool { return len(a) <= 253 && hostPattern.MatchString(a) }
