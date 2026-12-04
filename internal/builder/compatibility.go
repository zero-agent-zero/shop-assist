package builder

type Check struct {
	Rule     string `json:"rule"`
	Status   string `json:"status"`
	Actual   string `json:"actual,omitempty"`
	Expected string `json:"expected,omitempty"`
}

func CheckCompatibility(selections []Selection) []Check {
	specs := make(map[Category]Specs, len(selections))
	for _, selection := range selections {
		specs[selection.Category] = NormalizeSpecs(selection.Specs)
	}
	board := specs[Motherboard]
	return []Check{
		compare("cpu_socket", specs[CPU].Socket, board.Socket, socketPattern.MatchString),
		compare("memory_generation", specs[Memory].Memory, board.Memory, memoryPattern.MatchString),
	}
}

func compare(rule, actual, expected string, valid func(string) bool) Check {
	check := Check{Rule: rule, Status: "insufficient", Actual: actual, Expected: expected}
	if valid(actual) && valid(expected) {
		check.Status = "mismatch"
		if actual == expected {
			check.Status = "match"
		}
	}
	return check
}
