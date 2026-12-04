package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
	"github.com/verbaux/grove/internal/config"
)

func init() {
	listCmd.Flags().BoolP("plain", "p", false, "Print only worktree aliases, one per line")
	listCmd.Flags().Bool("json", false, "Output as JSON array")
	rootCmd.AddCommand(listCmd)
}

var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all worktrees",
	Long:  "Show a table of all active worktrees with their branch, path, port, note, detached mode, and git status.",
	RunE:  runList,
}

func runList(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}

	root, err := config.FindRoot(cwd)
	if err != nil {
		return err
	}

	rows, err := buildWorktreeRows(root)
	if err != nil {
		return err
	}

	if len(rows) == 0 {
		fmt.Println("No worktrees found.")
		return nil
	}

	jsonOut, _ := cmd.Flags().GetBool("json")
	if jsonOut {
		type jsonRow struct {
			Index     int            `json:"index"`
			Name      string         `json:"name"`
			Branch    string         `json:"branch"`
			Path      string         `json:"path"`
			Port      int            `json:"port,omitempty"`
			Ports     map[string]int `json:"ports,omitempty"`
			Protected bool           `json:"protected,omitempty"`
			Detached  bool           `json:"detached,omitempty"`
			Note      string         `json:"note,omitempty"`
			Status    string         `json:"status"`
		}
		out := make([]jsonRow, len(rows))
		for i, r := range rows {
			out[i] = jsonRow{Index: r.Index, Name: r.Name, Branch: r.Branch, Path: r.Path, Port: r.Port, Ports: r.Ports, Protected: r.Protected, Detached: r.Detached, Note: r.Note, Status: r.Status}
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}

	plain, _ := cmd.Flags().GetBool("plain")
	if plain {
		for _, r := range rows {
			if r.Name != "?" && r.Name != "main" {
				fmt.Println(r.Name)
			}
		}
		return nil
	}

	fmt.Println(renderTable(rows))
	return nil
}

func renderTable(rows []worktreeRow) string {
	header := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("241"))
	idxStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	mainStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("33")) // blue
	nameStyle := lipgloss.NewStyle().Bold(true)
	cleanStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("34"))  // green
	dirtyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("214")) // orange

	// Calculate column widths dynamically based on content.
	idxW := len("#")
	nameW := len("NAME")
	branchW := len("BRANCH")
	pathW := len("PATH")
	portW := len("PORT")
	noteW := len("NOTE")

	for _, r := range rows {
		w := len(fmt.Sprintf("%d", r.Index))
		if w > idxW {
			idxW = w
		}
		if len(r.Name) > nameW {
			nameW = len(r.Name)
		}
		if len(r.Branch) > branchW {
			branchW = len(r.Branch)
		}
		if len(r.Path) > pathW {
			pathW = len(r.Path)
		}
		if w := len(portStr(r.Port)); w > portW {
			portW = w
		}
		if w := lipgloss.Width(displayNote(r.Note)); w > noteW {
			noteW = w
		}
	}

	pad := func(s string, w int) string {
		return s + strings.Repeat(" ", w-lipgloss.Width(s)+2)
	}

	var sb strings.Builder

	sb.WriteString(
		header.Render(pad("#", idxW)) +
			header.Render(pad("NAME", nameW)) +
			header.Render(pad("BRANCH", branchW)) +
			header.Render(pad("PATH", pathW)) +
			header.Render(pad("PORT", portW)) +
			header.Render(pad("NOTE", noteW)) +
			header.Render("STATUS") + "\n",
	)

	for _, r := range rows {
		statusStr := "✓ clean"
		statusRendered := cleanStyle.Render(statusStr)
		if r.Status != "clean" {
			statusStr = r.Status
			statusRendered = dirtyStyle.Render(statusStr)
		}
		if r.Protected {
			statusRendered = "protected, " + statusRendered
		}
		if r.Detached {
			statusRendered = "detached, " + statusRendered
		}

		name := nameStyle.Render(pad(r.Name, nameW))
		if r.IsMain {
			name = mainStyle.Render(pad(r.Name, nameW))
		}

		idx := idxStyle.Render(pad(fmt.Sprintf("%d", r.Index), idxW))

		sb.WriteString(
			idx +
				name +
				pad(r.Branch, branchW) +
				pad(r.Path, pathW) +
				pad(portStr(r.Port), portW) +
				pad(displayNote(r.Note), noteW) +
				statusRendered + "\n",
		)
	}

	return sb.String()
}

func portStr(p int) string {
	if p == 0 {
		return "-"
	}
	return fmt.Sprintf("%d", p)
}
