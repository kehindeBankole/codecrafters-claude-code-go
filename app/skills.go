package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Skill is one .claude/skills/<name>/SKILL.md file.
type Skill struct {
	Name        string
	Description string
	Body        string // everything after the closing ---
}

const skillsDir = ".claude/skills"

// discoverSkills loads every skill under .claude/skills, sorted by folder name.
func discoverSkills() []Skill {
	paths, _ := filepath.Glob(filepath.Join(skillsDir, "*", "SKILL.md"))
	var skills []Skill
	for _, path := range paths {
		skill, err := loadSkill(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "skipping skill %s: %v\n", path, err)
			continue
		}
		skills = append(skills, skill)
	}
	return skills
}

// loadSkill reads a SKILL.md file and splits it into frontmatter and body.
func loadSkill(path string) (Skill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")

	// The folder name is the default; frontmatter `name:` overrides it.
	skill := Skill{Name: filepath.Base(filepath.Dir(path))}

	if !strings.HasPrefix(text, "---\n") {
		skill.Body = strings.TrimSpace(text)
		return skill, nil
	}
	rest := text[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end == -1 {
		return Skill{}, fmt.Errorf("frontmatter has no closing ---")
	}
	frontmatter := rest[:end]
	body := rest[end+len("\n---"):]
	// Drop the rest of the closing --- line.
	if newline := strings.Index(body, "\n"); newline != -1 {
		body = body[newline+1:]
	} else {
		body = ""
	}
	skill.Body = strings.TrimSpace(body)

	for _, line := range strings.Split(frontmatter, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch strings.TrimSpace(key) {
		case "name":
			skill.Name = value
		case "description":
			skill.Description = value
		}
	}
	return skill, nil
}

// skillsSystemPrompt lists each skill's name and description (level 1).
func skillsSystemPrompt(skills []Skill) string {
	var b strings.Builder
	b.WriteString("You have access to the following skills:\n\n")
	for _, s := range skills {
		fmt.Fprintf(&b, "- %s: %s\n", s.Name, s.Description)
	}
	return strings.TrimRight(b.String(), "\n")
}

// expandSlashCommand turns "/name args" into that skill's body (level 2).
// Anything after the name is appended to the body. If the prompt is not a
// slash command or names no known skill, the prompt is returned unchanged.
func expandSlashCommand(prompt string) string {
	if !strings.HasPrefix(prompt, "/") {
		return prompt
	}
	fields := strings.Fields(prompt[1:])
	if len(fields) == 0 {
		return prompt
	}
	name := fields[0]
	args := strings.TrimSpace(strings.TrimPrefix(prompt[1:], name))
	// Reject names that could escape the skills folder, like "/../x".
	if strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return prompt
	}
	skill, err := loadSkill(filepath.Join(skillsDir, name, "SKILL.md"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "no skill %q (%v), sending prompt as is\n", name, err)
		return prompt
	}
	if args == "" {
		return skill.Body
	}
	return skill.Body + "\n\n" + args
}
