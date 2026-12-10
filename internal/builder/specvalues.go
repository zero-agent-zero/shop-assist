package builder

import "slices"

// SpecValues returns the accepted values of a spec field with a closed set.
func SpecValues(field string) []string {
	switch field {
	case "socket", "sockets":
		return slices.Clone(knownSockets)
	case "memory":
		return []string{"DDR1", "DDR2", "DDR3", "DDR4", "DDR5"}
	case "formFactor", "formFactors":
		return slices.Clone(knownFormFactors)
	case "driveType":
		return slices.Clone(knownDriveTypes)
	default:
		return nil
	}
}
