package runtime

import (
	"fmt"
	"os/exec"
)

type RuntimeCheck struct {
	Name    string
	Found   bool
	Install string
}

func CheckAll() []RuntimeCheck {
	return []RuntimeCheck{
		CheckPython(),
		CheckNode(),
		CheckBun(),
		CheckDeno(),
		CheckTsx(),
	}
}

func CheckPython() RuntimeCheck {
	_, err := exec.LookPath("python3.12")
	if err != nil {
		_, err = exec.LookPath("python3")
	}
	return RuntimeCheck{
		Name:    "python3.12",
		Found:   err == nil,
		Install: "brew install python@3.12 or apt install python3.12",
	}
}

func CheckNode() RuntimeCheck {
	_, err := exec.LookPath("node")
	return RuntimeCheck{
		Name:    "node",
		Found:   err == nil,
		Install: "nvm install 22 or brew install node@22",
	}
}

func CheckBun() RuntimeCheck {
	_, err := exec.LookPath("bun")
	return RuntimeCheck{
		Name:    "bun",
		Found:   err == nil,
		Install: "curl -fsSL https://bun.sh/install | bash",
	}
}

func CheckDeno() RuntimeCheck {
	_, err := exec.LookPath("deno")
	return RuntimeCheck{
		Name:    "deno",
		Found:   err == nil,
		Install: "curl -fsSL https://deno.land/install.sh | sh",
	}
}

func CheckTsx() RuntimeCheck {
	_, err := exec.LookPath("tsx")
	return RuntimeCheck{
		Name:    "tsx",
		Found:   err == nil,
		Install: "npm install -g tsx",
	}
}

func CheckESBuild() RuntimeCheck {
	_, err := exec.LookPath("esbuild")
	return RuntimeCheck{
		Name:    "esbuild",
		Found:   err == nil,
		Install: "npm install -g esbuild",
	}
}

func PrintChecks() {
	checks := CheckAll()
	fmt.Println("Runtime availability check:")
	fmt.Println()
	for _, c := range checks {
		status := "✓"
		if !c.Found {
			status = "✗"
		}
		fmt.Printf("  %s %s\n", status, c.Name)
		if !c.Found {
			fmt.Printf("    Install: %s\n", c.Install)
		}
	}
	fmt.Println()

	allFound := true
	for _, c := range checks {
		if !c.Found {
			allFound = false
			break
		}
	}

	if allFound {
		fmt.Println("All runtimes are available!")
	} else {
		fmt.Println("Some runtimes are missing. Install them to enable full local development.")
	}
}
