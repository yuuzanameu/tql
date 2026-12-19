package queries

import (
	"errors"
	"strings"
)

// Portable says why a new file or folder should not be called name: the folders
// are shared between machines, and Windows cannot have these. ':' is the worst of
// them there, writing into a hidden part of another file.
func Portable(name string) error {
	if strings.ContainsAny(name, `<>:"|?*`) {
		return errors.New(`a name cannot hold < > : " | ? or *`)
	}
	if strings.HasSuffix(name, ".") {
		return errors.New("a name cannot end with a dot")
	}
	base, _, _ := strings.Cut(name, ".")
	switch base = strings.ToUpper(strings.TrimRight(base, " ")); {
	case base == "CON", base == "PRN", base == "AUX", base == "NUL",
		len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9':
		return errors.New(name + " is a name Windows keeps for itself")
	}
	return nil
}

// CheckNew is CheckName for a name about to be given.
func CheckNew(name string) error {
	if err := CheckName(name); err != nil {
		return err
	}
	return Portable(name)
}
