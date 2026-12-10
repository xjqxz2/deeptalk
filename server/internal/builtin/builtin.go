// Package builtin 提供随二进制发布、对所有用户生效的内置技能。
//
// 与 `internal/personal` 的用户技能的区别：
//   - 用户技能存数据库、按 user_id 隔离、用户自己上传和开关；
//   - 内置技能编译进二进制（go:embed），所有用户都能用，用户既看不到也改不了。
//
// 之所以要这一层：像「写应用时应该怎么设计接口」这类约定，
// 是产品的口径而不是用户的个人偏好，不该让每个用户自己上传一遍。
package builtin

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"
)

//go:embed skills/*.md
var skillFiles embed.FS

// Skill 是一个内置技能。
type Skill struct {
	Slug        string // 文件名（不含扩展名），用于稳定引用与排序
	Name        string // 展示名，取自正文第一行的一级标题
	Description string // 一句话描述，取自标题后的第一段
	Content     string // 完整正文
}

// skills 在包初始化时解析一次：内置内容是编译进二进制的常量，
// 每次请求都重新读文件没有意义。
var skills = mustLoad()

// Skills 返回全部内置技能（按 Slug 排序，保证提示词稳定）。
func Skills() []Skill {
	out := make([]Skill, len(skills))
	copy(out, skills)
	return out
}

// mustLoad 读取并解析所有内置技能；内容有问题时直接 panic——
// 内置技能是编译期资源，读不出来说明打包坏了，越早发现越好。
func mustLoad() []Skill {
	entries, err := skillFiles.ReadDir("skills")
	if err != nil {
		panic(fmt.Sprintf("builtin: 读取内置技能目录失败: %v", err))
	}
	out := make([]Skill, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		raw, err := skillFiles.ReadFile(path.Join("skills", entry.Name()))
		if err != nil {
			panic(fmt.Sprintf("builtin: 读取 %s 失败: %v", entry.Name(), err))
		}
		out = append(out, parseSkill(strings.TrimSuffix(entry.Name(), ".md"), string(raw)))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out
}

// parseSkill 从 Markdown 正文里取标题与描述，正文保持原样。
func parseSkill(slug, raw string) Skill {
	content := strings.TrimSpace(raw)
	skill := Skill{Slug: slug, Content: content}
	lines := strings.Split(content, "\n")
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") {
			skill.Name = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			// 正文里去掉这一行标题：渲染时 Name 会单独加一次，
			// 留着会变成「#### 标题」紧跟「# 标题」的重复。
			rest := append([]string{}, lines[index+1:]...)
			skill.Content = strings.TrimSpace(strings.Join(rest, "\n"))
			// 标题后的第一段非空行作为描述，取不到就留空。
			for _, rest := range lines[index+1:] {
				candidate := strings.TrimSpace(rest)
				if candidate == "" || strings.HasPrefix(candidate, "#") {
					continue
				}
				skill.Description = candidate
				break
			}
		}
		break
	}
	if skill.Name == "" {
		// 没有一级标题就退化用文件名，至少不让提示词里出现空标题。
		skill.Name = slug
	}
	return skill
}
