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
	return provider{"backend", "typescript", "0.2.0", "review-required", 1, []templatePin{
		{"LICENSE", "LICENSE", "98a2c8a0c0918764206d58f7c9582766ebfb7272da2d980d65fb412d5b263aa0"},
		{".gitignore", "scaffolds/fastify-foundation/.gitignore", "a459038af144bb649dd32c98f20e160838ec500ed5580fb1669ed0860196e140"},
		{"README.md", "scaffolds/fastify-foundation/README.md", "86936cab3e2113f6b9c94135795e4b6560c8ad2314723cb5b3afd33d0a129526"},
		{"integration/membership-postgres.ts", "scaffolds/fastify-foundation/integration/membership-postgres.ts", "5738c61ad289218b92b077106fd42cfcc94c8a3dc5300563dc5f8d302c6f28e8"},
		{"integration/postgres.ts", "scaffolds/fastify-foundation/integration/postgres.ts", "16f87aeb73cf41ef81f6d31531d4fb20c29f3965891dea95f58cd95c8573073b"},
		{"integration/resource-postgres.ts", "scaffolds/fastify-foundation/integration/resource-postgres.ts", "007345924d391f080a6bc6ec53f1568678cfd2ded77657b67eb07e312982e003"},
		{"integration/spatial-postgres.ts", "scaffolds/fastify-foundation/integration/spatial-postgres.ts", "d30886c6e2def68d8cc49e8cdeca2a4690b735f8d5b6cbcb01c17bee2f1c2fa5"},
		{"migrations/001_sample_records.sql", "scaffolds/fastify-foundation/migrations/001_sample_records.sql", "dcb8a733f5b0e5f88a9ccd7fcc34d4bc1b63143760c028fea50b84ff0a863000"},
		{"migrations/002_resource_records.sql", "scaffolds/fastify-foundation/migrations/002_resource_records.sql", "c6d3405e9f99a7742b6199fafafa9c59baacaa79df56ece8f5b2e4fba2f7df40"},
		{"migrations/003_memberships.sql", "scaffolds/fastify-foundation/migrations/003_memberships.sql", "a41fd2e85a6b727c36affd318e1ca27d670201a345d8c11ad74db593e71a52a7"},
		{"migrations/004_spatial_points.sql", "scaffolds/fastify-foundation/migrations/004_spatial_points.sql", "65c58d176ef5e7c5d67a17921c14d631da9de7dfbb70a0b8c77667d9f51f5344"},
		{"package-lock.json", "scaffolds/fastify-foundation/package-lock.json", "2fce274642b5fb860d8dbced899039464b793822c8d8ed4eba5201789fb242a8"},
		{"package.json", "scaffolds/fastify-foundation/package.json", "93f1d3f67a8f5d17356c1286a0d0f2f97111a989ea70bd8b87a4a49e185d0f46"},
		{"scripts/test-postgis.sh", "scaffolds/fastify-foundation/scripts/test-postgis.sh", "3301541c3bb62294af94c67f0ad72950659d907719704a38e659485053340215"},
		{"scripts/test-postgres.sh", "scaffolds/fastify-foundation/scripts/test-postgres.sh", "b1609d029453dd8b78e1337bb6d8cb7c75afa933e1600af60557f7e03ab3d4d3"},
		{"src/admin.ts", "scaffolds/fastify-foundation/src/admin.ts", "36e804f1e83325d63805dd0efa6f2fefe7dee33300a2fbd65604dc8fa5edbcd6"},
		{"src/app.ts", "scaffolds/fastify-foundation/src/app.ts", "abcd5f48eed19628bdbb9be3ca4f035ddf6437e7e4070e7689ccc59c66fdae8b"},
		{"src/crud.ts", "scaffolds/fastify-foundation/src/crud.ts", "3b0685f3cdcc812c24429371c2197b55b59577f049ce24a30dee17b6862ed812"},
		{"src/geo.ts", "scaffolds/fastify-foundation/src/geo.ts", "e2e7ef82c1a65918d7aa2b1ec16dea7c83ffab92b2f7c03e19050314972cd9cd"},
		{"src/geojson.ts", "scaffolds/fastify-foundation/src/geojson.ts", "58cf542228d27aa324beb728c51bc7241e9bc52362e0da971617479c75efb0c2"},
		{"src/identity-providers.ts", "scaffolds/fastify-foundation/src/identity-providers.ts", "02d75bc78bf3c4762e46481d5e7037b52be80fecab60b4adb5c7531378bf386d"},
		{"src/identity.ts", "scaffolds/fastify-foundation/src/identity.ts", "d4bb530e76063f44a921a3068bbf5dc6e2b9abba5b159725f2ad578c8af37d51"},
		{"src/main.ts", "scaffolds/fastify-foundation/src/main.ts", "af0b647ecf90c4dc5cbbddb2ab2cb2de29c4c222153b73e8db55dbe1817a8495"},
		{"src/membership-postgres.ts", "scaffolds/fastify-foundation/src/membership-postgres.ts", "a44e853d1e15ddb80884d3dd62141936a5a9712d3adc3721253b4019a20bbaa4"},
		{"src/postgres.ts", "scaffolds/fastify-foundation/src/postgres.ts", "b45867cf571294288d39b4882723cc6e2f6730ef9128cf38fc825cf385b84b97"},
		{"src/record-postgres.ts", "scaffolds/fastify-foundation/src/record-postgres.ts", "0669f053a586ce50f8c229989f9f2475e7167fd17d70d1decfd11595cabb5dfa"},
		{"src/resource.ts", "scaffolds/fastify-foundation/src/resource.ts", "06e8db2b9775a7ea7f44ac85b0adc334648e31ab9b9b17ce00f629f2709cd02c"},
		{"src/spatial-postgres.ts", "scaffolds/fastify-foundation/src/spatial-postgres.ts", "795c917089e268633cb7b3df6b66263c973d5fe6388bb9770d985168a3a27260"},
		{"test/admin.test.ts", "scaffolds/fastify-foundation/test/admin.test.ts", "97f94f0410bff6d1e2d04372fb3325b9c74e32d517818075fae516ce2f12b6bd"},
		{"test/crud.test.ts", "scaffolds/fastify-foundation/test/crud.test.ts", "d3a1a934432534d72ad8d17c7b0b0de8ff243eb3b9ea02db7c7e75d8329f120c"},
		{"test/foundation.test.ts", "scaffolds/fastify-foundation/test/foundation.test.ts", "d980a5feb2fb9d3685ccd0262ca793c3691e9de16b2bea6b8a3e75e6821eebcf"},
		{"test/geojson.test.ts", "scaffolds/fastify-foundation/test/geojson.test.ts", "aab93630f9dcc72aa00eca3bc2c3e560bed05d95729ddf62c76786662edb2a33"},
		{"test/identity-providers.test.ts", "scaffolds/fastify-foundation/test/identity-providers.test.ts", "c4c66168ccbdd2aab29f4fadc313227568d9ef6814ea178e2ca0113c53a58a67"},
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
