package main

import "strings"

// usesAPIKey is an api or agent project whose callers send the one configured API_KEY.
func usesAPIKey(opts newOptions) bool {
	return (opts.typ == "api" || opts.typ == "agent") && opts.auth == "apikey"
}

func apiKeySection() (string, string) {
	section := "\n## Callers send API_KEY in the X-API-Key header; ApiKeys checks it.\n" +
		"auth:\n  user: Member\n  apiKey:\n    resolver: ApiKeys\n"
	return section, "  api.key: \"%env(API_KEY)%\"\n"
}

const apiKeysSource = `module @NS@.web.api_keys;
import @NS@.domain.member as member;
import crypt;
import gebweb;

/** Accepts the one configured key; comparing digests keeps the key out of the comparison's timing. */
export class ApiKeys implements gebweb.ApiKeyResolver {
    string digest;

    func ApiKeys(@Param("api.key") string key) {
        if (key.length() < 16) {
            throw ValueError("api.key must be at least 16 characters; set API_KEY");
        }
        this.digest = crypt.sha256(key);
    }

    func findByKey(string key): ?any {
        return crypt.sha256(key) == this.digest ? member.Member("api-client", ["client"]) : null;
    }
}
`

// apiKeyTests routes the generated app test's requests through helpers that send the key.
func apiKeyTests(test string) string {
	test = strings.ReplaceAll(test, "this.client.get(", "this.get(")
	test = strings.ReplaceAll(test, "this.client.post(", "this.post(")
	test = strings.Replace(test, "import gebweb;\n", "import gebweb;\nimport gebweb.testclient as testclient;\nimport sys;\n", 1)
	helpers := `
    func keyed(): dict<string, string> {
        return {"X-API-Key": sys.getenv("API_KEY") as string};
    }

    func get(string path): testclient.TestResponse {
        return this.client.request("GET", path, null, this.keyed());
    }

    func post(string path, any body): testclient.TestResponse {
        return this.client.request("POST", path, body, this.keyed());
    }

    @test
    func theApiNeedsTheKey(): void {
        let wrong = {"X-API-Key": "wrong-key-of-enough-length"};

        this.client.get("/widgets").assertStatus(401);
        this.client.request("GET", "/widgets", null, wrong).assertStatus(401);
    }
`
	return strings.Replace(test, "\n    @test\n    func indexReturns200", helpers+"\n    @test\n    func indexReturns200", 1)
}
