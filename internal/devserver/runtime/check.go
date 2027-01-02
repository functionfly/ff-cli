package runtime

import (
	"fmt"
	"os/exec"
)

type Check struct {
	Name    string
	Found   bool
	Install string
}

func CheckAll() []Check {
	return []Check{
		CheckPython(),
		CheckNode(),
		CheckBun(),
		CheckDeno(),
		CheckTsx(),
	}
}

func CheckPython() Check {
	_, err := exec.LookPath("python3.12")
	if err != nil {
		_, err = exec.LookPath("python3")
	}
	return Check{
		Name:    "python3.12",
		Found:   err == nil,
		Install: "brew install python@3.12 or apt install python3.12",
	}
}

func CheckNode() Check {
	_, err := exec.LookPath("node")
	return Check{
		Name:    "node",
		Found:   err == nil,
		Install: "nvm install 22 or brew install node@22",
	}
}

func CheckBun() Check {
	_, err := exec.LookPath("bun")
	return Check{
		Name:    "bun",
		Found:   err == nil,
		Install: "curl -fsSL https://bun.sh/install | bash",
	}
}

func CheckDeno() Check {
	_, err := exec.LookPath("deno")
	return Check{
		Name:    "deno",
		Found:   err == nil,
		Install: "curl -fsSL https://deno.land/install.sh | sh",
	}
}

func CheckTsx() Check {
	_, err := exec.LookPath("tsx")
	return Check{
		Name:    "tsx",
		Found:   err == nil,
		Install: "npm install -g tsx",
	}
}

func CheckESBuild() Check {
	_, err := exec.LookPath("esbuild")
	return Check{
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
