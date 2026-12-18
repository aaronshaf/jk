package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/aaronshaf/jk/internal/apperr"
	"github.com/spf13/cobra"
)

func newAPICmd(env *Env) *cobra.Command {
	var data string
	var contentType string
	var tree string
	var depth int
	var include bool

	cmd := &cobra.Command{
		Use:   "api <method> <path>",
		Short: "Send a raw authenticated request to the Jenkins REST API",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			method := strings.ToUpper(strings.TrimSpace(args[0]))
			apiPath := strings.TrimSpace(args[1])
			if apiPath == "" {
				return apperr.New(apperr.KindUsage, "API path is required")
			}
			if !strings.HasPrefix(apiPath, "/") {
				apiPath = "/" + apiPath
			}
			if tree != "" || depth > 0 {
				u, err := url.Parse(apiPath)
				if err != nil {
					return apperr.Wrap(apperr.KindUsage, err, "Invalid API path %q: %v", apiPath, err)
				}
				q := u.Query()
				if tree != "" {
					q.Set("tree", tree)
				}
				if depth > 0 {
					q.Set("depth", strconv.Itoa(depth))
				}
				u.RawQuery = q.Encode()
				apiPath = u.String()
			}
			ops, err := env.operations()
			if err != nil {
				return err
			}
			var body []byte
			if data != "" {
				body = []byte(data)
			}
			resp, err := ops.RawAPI(cmd.Context(), method, apiPath, contentType, body)
			if err != nil {
				return err
			}
			if include {
				fmt.Fprintf(env.Stdout, "HTTP %d\n", resp.Status)
				if resp.ContentType != "" {
					fmt.Fprintf(env.Stdout, "Content-Type: %s\n", resp.ContentType)
				}
				if resp.Location != "" {
					fmt.Fprintf(env.Stdout, "Location: %s\n", resp.Location)
				}
				fmt.Fprintln(env.Stdout)
			}
			if len(resp.Body) > 0 {
				var pretty bytes.Buffer
				if json.Indent(&pretty, resp.Body, "", "  ") == nil {
					env.println(pretty.String())
				} else {
					fmt.Fprint(env.Stdout, string(resp.Body))
					if !bytes.HasSuffix(resp.Body, []byte("\n")) {
						env.println("")
					}
				}
			}
			if resp.Status == 401 || resp.Status == 403 {
				return &apperr.Error{Kind: apperr.KindAuth, Message: fmt.Sprintf("HTTP %d", resp.Status), StatusCode: resp.Status}
			}
			if resp.Status == 404 {
				return &apperr.Error{Kind: apperr.KindNotFound, Message: fmt.Sprintf("HTTP 404: %s", apiPath), StatusCode: 404}
			}
			if resp.Status >= 400 {
				return &apperr.Error{Kind: apperr.KindNetwork, Message: fmt.Sprintf("HTTP %d", resp.Status), StatusCode: resp.Status}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&data, "data", "d", "", "Request body payload")
	cmd.Flags().StringVar(&contentType, "content-type", "", "Request Content-Type header")
	cmd.Flags().StringVar(&tree, "tree", "", "Jenkins tree query parameter")
	cmd.Flags().IntVar(&depth, "depth", 0, "Jenkins depth query parameter")
	cmd.Flags().BoolVarP(&include, "include", "i", false, "Include response status and key headers")
	return cmd
}
