package cli

import (
	"io"
	"os"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/aaronshaf/jk/internal/output"
)

func printStructured(env *Env, mode, rootTag, itemTag string, v any, human func()) error {
	switch mode {
	case "json":
		env.println(output.JSON(v))
	case "xml":
		env.println(output.GenericXML(rootTag, itemTag, v))
	default:
		human()
	}
	return nil
}

func printActionOK(env *Env, mode, action, msg string) error {
	switch mode {
	case "json":
		env.println(output.JSON(output.ActionResult{Status: "ok", Action: action}))
	case "xml":
		env.println(output.ActionXML(output.ActionResult{Status: "ok", Action: action}))
	default:
		env.println(env.outStyle().Green("✓ " + msg))
	}
	return nil
}

func readXMLSource(inline, filePath string) (string, error) {
	if strings.TrimSpace(filePath) != "" {
		b, err := os.ReadFile(filePath)
		if err != nil {
			return "", apperr.Wrap(apperr.KindUsage, err, "Cannot read XML file %q: %v", filePath, err)
		}
		return string(b), nil
	}
	return inline, nil
}

// streamZipOut opens outFile or returns env.Stdout for --zip downloads.
func streamZipOut(env *Env, outFile string, fn func(w io.Writer) error) error {
	var dst io.Writer = env.Stdout
	if outFile != "" {
		fh, err := os.Create(outFile)
		if err != nil {
			return apperr.Wrap(apperr.KindInternal, err, "Cannot create output file: %v", err)
		}
		defer func() { _ = fh.Close() }()
		dst = fh
	}
	return fn(dst)
}
