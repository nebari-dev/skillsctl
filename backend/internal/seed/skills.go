package seed

// DefaultSkills returns the built-in skills that should be seeded on startup.
// Content is loaded at build time and passed in from main.go.
func DefaultSkills(skillsctlUsageContent []byte) []Skill {
	return []Skill{
		{
			Name:        "skillsctl-usage",
			Description: "Use when finding, installing, updating, or publishing agent skills with the skillsctl CLI, or when skillsctl is missing, not configured, or not authenticated. Covers locating the binary, registry setup, login, search, install, and publish.",
			Tags:        []string{"cli", "getting-started"},
			Content:     skillsctlUsageContent,
		},
	}
}
