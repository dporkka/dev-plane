package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
)

// The candidate shares the canonical registry but is intentionally not an
// embedded generation provider. These are original foundation bytes, never
// a private product source or a caller-supplied scaffold.
func fastifyCandidate() provider {
	return provider{"backend", "typescript", "0.1.0", "review-required", 1, []templatePin{
		{"LICENSE", "LICENSE", "98a2c8a0c0918764206d58f7c9582766ebfb7272da2d980d65fb412d5b263aa0"},
		{".gitignore", "scaffolds/fastify-foundation/.gitignore", "a459038af144bb649dd32c98f20e160838ec500ed5580fb1669ed0860196e140"},
		{"README.md", "scaffolds/fastify-foundation/README.md", "7acf600a282c64f92ff45cd7d89915efe0845f7bdbd997e604fc278a94f8f7fb"},
		{"integration/postgres.ts", "scaffolds/fastify-foundation/integration/postgres.ts", "16f87aeb73cf41ef81f6d31531d4fb20c29f3965891dea95f58cd95c8573073b"},
		{"integration/resource-postgres.ts", "scaffolds/fastify-foundation/integration/resource-postgres.ts", "007345924d391f080a6bc6ec53f1568678cfd2ded77657b67eb07e312982e003"},
		{"migrations/001_sample_records.sql", "scaffolds/fastify-foundation/migrations/001_sample_records.sql", "dcb8a733f5b0e5f88a9ccd7fcc34d4bc1b63143760c028fea50b84ff0a863000"},
		{"migrations/002_resource_records.sql", "scaffolds/fastify-foundation/migrations/002_resource_records.sql", "c6d3405e9f99a7742b6199fafafa9c59baacaa79df56ece8f5b2e4fba2f7df40"},
		{"package-lock.json", "scaffolds/fastify-foundation/package-lock.json", "07533329bb578a3515b1ba7dddcfab49d4e5dce7fb47f14e773eaf6ae050bdb1"},
		{"package.json", "scaffolds/fastify-foundation/package.json", "7d045a38853b6cab2ba36b6019e7898d72134b3945d9ec1bf634cb700f67d3ae"},
		{"scripts/test-postgres.sh", "scaffolds/fastify-foundation/scripts/test-postgres.sh", "393e52830e8eb4b49ef026c0ce6b2299ad4e6fc465510e7867d927e077b1ca42"},
		{"src/app.ts", "scaffolds/fastify-foundation/src/app.ts", "abcd5f48eed19628bdbb9be3ca4f035ddf6437e7e4070e7689ccc59c66fdae8b"},
		{"src/crud.ts", "scaffolds/fastify-foundation/src/crud.ts", "3b0685f3cdcc812c24429371c2197b55b59577f049ce24a30dee17b6862ed812"},
		{"src/geo.ts", "scaffolds/fastify-foundation/src/geo.ts", "e2e7ef82c1a65918d7aa2b1ec16dea7c83ffab92b2f7c03e19050314972cd9cd"},
		{"src/identity.ts", "scaffolds/fastify-foundation/src/identity.ts", "d4bb530e76063f44a921a3068bbf5dc6e2b9abba5b159725f2ad578c8af37d51"},
		{"src/main.ts", "scaffolds/fastify-foundation/src/main.ts", "af0b647ecf90c4dc5cbbddb2ab2cb2de29c4c222153b73e8db55dbe1817a8495"},
		{"src/postgres.ts", "scaffolds/fastify-foundation/src/postgres.ts", "b45867cf571294288d39b4882723cc6e2f6730ef9128cf38fc825cf385b84b97"},
		{"src/record-postgres.ts", "scaffolds/fastify-foundation/src/record-postgres.ts", "0669f053a586ce50f8c229989f9f2475e7167fd17d70d1decfd11595cabb5dfa"},
		{"src/resource.ts", "scaffolds/fastify-foundation/src/resource.ts", "06e8db2b9775a7ea7f44ac85b0adc334648e31ab9b9b17ce00f629f2709cd02c"},
		{"test/crud.test.ts", "scaffolds/fastify-foundation/test/crud.test.ts", "d3a1a934432534d72ad8d17c7b0b0de8ff243eb3b9ea02db7c7e75d8329f120c"},
		{"test/foundation.test.ts", "scaffolds/fastify-foundation/test/foundation.test.ts", "d980a5feb2fb9d3685ccd0262ca793c3691e9de16b2bea6b8a3e75e6821eebcf"},
		{"tsconfig.json", "scaffolds/fastify-foundation/tsconfig.json", "d1614402211c86c2f85afc7f753bcef53e7a7a31f55b300e36c4b289b16deba9"},
	}}
}

type foundationVerification struct {
	Mode                 string `json:"mode"`
	ProviderSHA256       string `json:"provider_sha256"`
	Files                int    `json:"files"`
	GenerationAuthorized bool   `json:"generation_authorized"`
}

// Verify exact source bytes, not release authority. Never write or execute
// any files from the supplied filesystem.
func verifyFoundationPins(source fs.FS) (foundationVerification, error) {
	var result foundationVerification
	p := fastifyCandidate()
	for _, pin := range p.Templates {
		f, err := source.Open(pin.Source)
		if err != nil {
			return result, fmt.Errorf("foundation pin unavailable: %s", pin.Source)
		}
		info, statErr := f.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxSourceFile {
			_ = f.Close()
			return result, fmt.Errorf("invalid foundation pin: %s", pin.Source)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxSourceFile+1))
		closeErr := f.Close()
		if readErr != nil || closeErr != nil || len(data) > maxSourceFile {
			return result, fmt.Errorf("cannot read bounded foundation pin: %s", pin.Source)
		}
		if err := verifyPin(pin, data); err != nil {
			return result, err
		}
	}
	return foundationVerification{Mode: "integrity-only", ProviderSHA256: providerIdentity(p), Files: len(p.Templates)}, nil
}

// The CLI uses a root-confined descriptor, checks file type before opening,
// and checks the opened identity again. The Unix open is nonblocking.
type rootedFoundationFS struct{ root *os.Root }

func (r rootedFoundationFS) Open(name string) (fs.File, error) {
	before, err := r.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > maxSourceFile {
		return nil, fmt.Errorf("foundation pin must be a bounded regular file")
	}
	file, err := openRootedFoundationPath(r.root, name)
	if err != nil {
		return nil, err
	}
	after, err := file.Stat()
	if err != nil || !after.Mode().IsRegular() || after.Size() > maxSourceFile || !os.SameFile(before, after) {
		_ = file.Close()
		return nil, fmt.Errorf("foundation pin changed or is not a bounded regular file")
	}
	return file, nil
}
