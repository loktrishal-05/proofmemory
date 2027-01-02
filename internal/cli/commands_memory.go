package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	contextfit "github.com/loktrishal-05/proofmemory/internal/context"
	"github.com/loktrishal-05/proofmemory/internal/gate"
	"github.com/loktrishal-05/proofmemory/internal/jsjson"
	"github.com/loktrishal-05/proofmemory/internal/meko"
	"github.com/loktrishal-05/proofmemory/internal/memory"
	"github.com/loktrishal-05/proofmemory/internal/safepath"
	"github.com/loktrishal-05/proofmemory/internal/security"
	"github.com/loktrishal-05/proofmemory/internal/store"
)

func commandShare(repo, id string, values parsedArgs, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	name, err := required(id, "ID")
	if err != nil {
		return 0, err
	}
	var memID *string
	if values.hasMemoryID {
		m := values.memoryID
		memID = &m
	}
	var dp *string
	if trimmed := jsjson.TrimSpace(os.Getenv("MEKO_DATAPACK_ID")); trimmed != "" {
		dp = &trimmed
	}
	preview, err := memory.Publication(repo, name, dp, memID)
	if err != nil {
		return 0, err
	}
	if preview.String("status") == "shared" {
		if err := printJSON(stdout, jsjson.New(
			"id", name,
			"status", preview.Get("status"),
			"confirmedBy", preview.Get("confirmedBy"),
			"note", "Already shared",
		)); err != nil {
			return 1, err
		}
		return 0, nil
	}
	if !values.confirm {
		if err := printJSON(stdout, preview); err != nil {
			return 1, err
		}
		return 2, nil
	}
	reader := func(plan *jsjson.Object) (string, bool, error) {
		return readConfirmation(stdin, stdout, stderr, plan, name)
	}
	var result *jsjson.Object
	if memID == nil {
		client, err := meko.FromEnvironment()
		if err != nil {
			return 0, err
		}
		result, err = memory.Share(repo, name, client, reader)
		if err != nil {
			return 0, err
		}
	} else {
		dpVal := ""
		if dp != nil {
			dpVal = *dp
		}
		result, err = memory.ShareReport(repo, name, memory.Report{MemoryID: *memID, DatapackID: dpVal}, reader)
		if err != nil {
			return 0, err
		}
	}
	if err := printJSON(stdout, result); err != nil {
		return 1, err
	}
	return 0, nil
}

func commandStandards(repo string, values parsedArgs, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	files := values.positionals[1:]
	firstFile := ""
	if len(files) > 0 {
		firstFile = files[0]
	}
	if _, err := required(firstFile, "FILE"); err != nil {
		return 0, err
	}
	var dpVal any
	dpStr := ""
	if trimmed := jsjson.TrimSpace(os.Getenv("MEKO_DATAPACK_ID")); trimmed != "" {
		dpVal = trimmed
		dpStr = trimmed
	}
	documents := make([]any, len(files))
	digests := make([]string, len(files))
	for i, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return 0, err
		}
		d := sha256Bytes(data)
		digests[i] = d
		documents[i] = jsjson.New("filename", filepath.Base(file), "digest", d)
		if err := standardsSecret(file, data); err != nil {
			return 0, err
		}
	}
	fields := jsjson.New("mode", "maintainer standards", "datapackId", dpVal, "documents", documents)
	rawFields := jsjson.Stringify(fields, 0)
	redacted, err := security.Redact(fields, security.Options{})
	if err != nil {
		return 0, err
	}
	if rawFields != jsjson.Stringify(redacted, 0) {
		return 0, &gate.InvalidInput{Message: "Check standard filenames and destination for secrets"}
	}
	previewDigest := sha256Bytes([]byte(rawFields))
	preview := jsjson.New("mode", "maintainer standards", "datapackId", dpVal, "documents", documents, "digest", previewDigest)
	if !values.confirm {
		if err := printJSON(stdout, preview); err != nil {
			return 1, err
		}
		return 2, nil
	}
	client, err := meko.FromEnvironment()
	if err != nil {
		return 0, err
	}
	line, ok, err := readConfirmation(stdin, stdout, stderr, preview, "standards")
	if err != nil {
		return 0, err
	}
	if !ok || line != "standards "+previewDigest {
		return 0, &gate.InvalidInput{Message: "Upload cancelled or confirmation mismatched"}
	}
	contents := make([][]byte, len(files))
	changed := client.DatapackID() != dpStr
	for i, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return 0, err
		}
		contents[i] = data
		if sha256Bytes(data) != digests[i] {
			changed = true
		}
	}
	if changed {
		return 0, &memory.PolicyError{Message: "Standards changed. Review a fresh preview"}
	}
	for i, file := range files {
		if err := standardsSecret(file, contents[i]); err != nil {
			return 0, err
		}
	}
	dir := store.StandardsDir(repo)
	if err := safepath.Check(dir); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0777); err != nil {
		return 0, err
	}
	for i, file := range files {
		filename := filepath.Base(file)
		target := filepath.Join(dir, filename)
		if err := safepath.Check(target); err != nil {
			return 0, err
		}
		status, err := client.UploadDocument(filename, contents[i])
		if err != nil {
			return 0, &meko.MekoUnavailable{Message: err.Error() + " Check the destination in the Meko portal and reconcile the datapack before retrying."}
		}
		if err := saveStandard(target, contents[i]); err != nil {
			return 0, fmt.Errorf("uploaded %s but could not save the approved copy: %w", filename, err)
		}
		if err := printJSON(stdout, jsjson.New("filename", filename, "status", status)); err != nil {
			return 1, err
		}
	}
	return 0, nil
}

func commandRecall(repo string, values parsedArgs, stdin io.Reader, stdout io.Writer) (int, error) {
	maxBytes, err := byteBudget("max-bytes", values.maxBytes, values.hasMaxBytes)
	if err != nil {
		return 0, err
	}
	maxResponseBytes, err := byteBudget("max-response-bytes", values.maxResponseBytes, values.hasMaxRespBytes)
	if err != nil {
		return 0, err
	}
	var mekoAnswer any
	hasMekoAnswer := false
	if values.hasMekoAnswer {
		if values.mekoAnswer != "-" || values.hasQuery {
			return 0, &gate.InvalidInput{Message: "Use --meko-answer - without --query to read JSON from stdin"}
		}
		mekoAnswer, err = readStdinJSON(stdin)
		if err != nil {
			return 0, err
		}
		hasMekoAnswer = true
	}
	var query *string
	if values.hasQuery {
		q := values.query
		query = &q
	}
	var ref *string
	if values.hasRef {
		r := values.ref
		ref = &r
	}
	var explain *bool
	if values.explain {
		b := true
		explain = &b
	}
	answer, err := memory.RecallDecisions(repo, memory.RecallRequest{
		Query:            query,
		MekoAnswer:       mekoAnswer,
		HasMekoAnswer:    hasMekoAnswer,
		Ref:              ref,
		Paths:            values.paths,
		Brief:            values.brief,
		Explain:          explain,
		MaxBytes:         maxBytes,
		MaxResponseBytes: maxResponseBytes,
	})
	if err != nil {
		return 0, err
	}
	serialized := contextfit.SerializeRecall(answer)
	if answer.String("commit") == "" {
		serialized += "\n"
	}
	if _, err := io.WriteString(stdout, serialized); err != nil {
		return 1, err
	}
	return 0, nil
}

// standardsSecret reports whether redacting the text would change it. The
// message names the file and never includes the secret.
func standardsSecret(file string, data []byte) error {
	if len(data) > store.MaxStandardSize {
		return &gate.InvalidInput{Message: "Standards must be at most 1 MiB per file"}
	}
	if !utf8.Valid(data) {
		return &gate.InvalidInput{Message: "Standards must be valid UTF-8 text. Save the document as UTF-8 and retry."}
	}
	text := string(data)
	redacted, err := security.Redact(text, security.Options{})
	if err != nil {
		return err
	}
	if redacted.(string) != text {
		name := filepath.Base(file)
		safeName, err := security.Redact(name, security.Options{})
		if err != nil || safeName != name {
			return &gate.InvalidInput{Message: "Check standard filenames and destination for secrets"}
		}
		return &gate.InvalidInput{Message: "Standard " + name + " contains a secret"}
	}
	return nil
}

func saveStandard(path string, data []byte) error {
	if err := safepath.Check(path); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(filepath.Dir(path)), ".standard-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		return errors.Join(err, temp.Close())
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func readStdinJSON(in io.Reader) (any, error) {
	raw, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(jsjson.DecodeBytes(raw), "\ufeff")
	parsed, err := jsjson.Parse(text)
	if err != nil {
		return nil, &gate.InvalidInput{Message: "Expected the complete knowledgebase_search answer as JSON on stdin"}
	}
	return parsed, nil
}

func sha256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
