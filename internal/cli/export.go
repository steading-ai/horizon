package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
)

// exportCategory names the category an exported resource counts toward in
// the completion record, by the Resource field that holds it.
var exportCategory = map[string]string{
	"area": "areas", "reference": "references", "record": "records", "relation": "relations",
	"contribution": "contributions", "decision": "decisions", "assessment": "assessments", "placement": "placements",
}

// ExportSummary is what horizon export prints once the file is complete.
type ExportSummary struct {
	File     string           `json:"file"`
	ExportID string           `json:"export_id"`
	Snapshot int64            `json:"snapshot"`
	Lines    int64            `json:"lines"`
	Counts   map[string]int64 `json:"counts"`
}

// newExportCommand is horizon export, written by hand at the contract's
// export command: it streams every page of ExportSnapshot to a file rather
// than printing one response.
func newExportCommand(a *app) *cobra.Command {
	var (
		file     string
		pageSize int32
	)
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Write a logical export of every resource and its history, at one snapshot, as JSON Lines",
		Long: `Read every page of ExportSnapshot and write them to --file as JSON Lines
(docs/export-format.md): first {"manifest": ...}, then one {"resource": ...}
for every revision of every resource and one {"changeset": ...} for every
ChangeSet, all as of the snapshot the export began at, and last
{"completion": ...} with the counts. The pages are written as they arrive,
so the export is never held in memory.

The file is written under a temporary name and renamed into place only when
the completion's counts match the lines written, so a file at --file is
whole. --file - writes to stdout instead, where nothing can be held back:
a stream that fails partway ends without its completion line, and the
command exits non-zero. When a file is complete, a summary naming it, the
snapshot, and the counts is printed. Interrupting the command leaves no
file behind.

The export is for inspection and interchange. It leaves out idempotency
receipts, secrets, and credentials, and horizon cannot restore from it; the
operator's recovery path is horizon admin snapshot and horizon admin restore.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if file == "" {
				return usageError{errors.New("--file is required: the file to write the export to, or - for stdout")}
			}
			cl, err := a.client(cmd)
			if err != nil {
				return err
			}
			out, commit, abort, err := exportTarget(cmd, file)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			sum, err := writeExport(ctx, cl.Service.ExportSnapshot, out, pageSize)
			if err != nil {
				abort()
				return err
			}
			if err := commit(); err != nil {
				return err
			}
			sum.File = file
			if file == "-" {
				return nil
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(sum)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "the file to write the export to, or - for stdout")
	cmd.Flags().Int32Var(&pageSize, "page-size", 0, "the most items each page carries; the service's default when unset")
	return cmd
}

// exportTarget opens where the export is written: a temporary file beside
// name, renamed onto it by commit, or stdout for "-".
func exportTarget(cmd *cobra.Command, name string) (out *bufio.Writer, commit func() error, abort func(), err error) {
	if name == "-" {
		w := bufio.NewWriter(cmd.OutOrStdout())
		return w, w.Flush, func() {}, nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".*.tmp")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create the export file: %w", err)
	}
	w := bufio.NewWriter(tmp)
	commit = func() error {
		err := errors.Join(w.Flush(), tmp.Sync(), tmp.Close())
		if err == nil {
			err = os.Rename(tmp.Name(), name)
		}
		if err == nil {
			err = syncDir(filepath.Dir(name))
		}
		if err != nil {
			_ = os.Remove(tmp.Name())
			return fmt.Errorf("write %s: %w", name, err)
		}
		return nil
	}
	abort = func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}
	return w, commit, abort, nil
}

// exportPage fetches one page of the export.
type exportPage func(context.Context, *horizonv1.ExportSnapshotRequest) (*horizonv1.ExportSnapshotResponse, error)

// writeExport writes every page, then checks the completion's counts
// against the lines it wrote.
func writeExport(ctx context.Context, page exportPage, out io.Writer, size int32) (*ExportSummary, error) {
	sum := &ExportSummary{Counts: map[string]int64{}}
	counted := map[string]int64{}
	var items int64
	token := ""
	for {
		res, err := page(ctx, &horizonv1.ExportSnapshotRequest{PageToken: token, PageSize: size})
		if err != nil {
			return nil, err
		}
		if m := res.GetManifest(); m != nil {
			if token != "" || sum.ExportID != "" {
				return nil, errors.New("the service sent a second manifest partway through the export")
			}
			sum.ExportID, sum.Snapshot = m.GetExportId(), m.GetSnapshot()
			if err := writeLine(out, "manifest", m); err != nil {
				return nil, err
			}
		} else if token == "" {
			return nil, errors.New("the service began the export without a manifest")
		}
		for _, it := range res.GetItems() {
			switch item := it.GetItem().(type) {
			case *horizonv1.ExportItem_Resource:
				name := resourceField(item.Resource)
				category, ok := exportCategory[name]
				if !ok {
					return nil, fmt.Errorf("the export holds a %q, which is not an exported resource", name)
				}
				counted[category]++
				err = writeLine(out, "resource", item.Resource)
			case *horizonv1.ExportItem_Changeset:
				counted["changesets"]++
				err = writeLine(out, "changeset", item.Changeset)
			default:
				err = errors.New("the export holds an item of a kind this build does not know")
			}
			if err != nil {
				return nil, err
			}
			items++
		}
		if c := res.GetCompletion(); c != nil {
			if res.GetNextPageToken() != "" {
				return nil, errors.New("the service completed the export and offered another page")
			}
			if err := checkCompletion(c, counted, items); err != nil {
				return nil, err
			}
			if err := writeLine(out, "completion", c); err != nil {
				return nil, err
			}
			sum.Counts, sum.Lines = c.GetCounts(), items+2
			return sum, nil
		}
		if res.GetNextPageToken() == "" {
			return nil, errors.New("the export ended without its completion record, so it is incomplete")
		}
		token = res.GetNextPageToken()
	}
}

// checkCompletion compares the completion's counts with what was written.
func checkCompletion(c *horizonv1.ExportCompletion, counted map[string]int64, items int64) error {
	var wrong []string
	names := maps.Clone(counted)
	maps.Copy(names, c.GetCounts())
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if c.GetCounts()[name] != counted[name] {
			wrong = append(wrong, fmt.Sprintf("%s: %d written, %d counted", name, counted[name], c.GetCounts()[name]))
		}
	}
	if c.GetTotal() != items {
		wrong = append(wrong, fmt.Sprintf("total: %d written, %d counted", items, c.GetTotal()))
	}
	if len(wrong) > 0 {
		return fmt.Errorf("the export is incomplete; its completion does not match what was written (%s)", strings.Join(wrong, "; "))
	}
	return nil
}

// resourceField is the name of the Resource field holding the resource.
func resourceField(r *horizonv1.Resource) string {
	m := r.ProtoReflect()
	f := m.WhichOneof(m.Descriptor().Oneofs().ByName("resource"))
	if f == nil {
		return ""
	}
	return string(f.Name())
}

// writeLine writes {"<key>": <msg as horizon's JSON>} and a newline.
func writeLine(out io.Writer, key string, msg proto.Message) error {
	raw, err := codec.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "{%q:%s}\n", key, raw)
	return err
}

// syncDir makes a rename into dir durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
