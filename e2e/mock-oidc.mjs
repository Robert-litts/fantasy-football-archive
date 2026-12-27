import http from "node:http";
import crypto from "node:crypto";

const host = process.env.MOCK_OIDC_HOST || "127.0.0.1";
const port = Number.parseInt(process.env.MOCK_OIDC_PORT || "9999", 10);
const issuer = (process.env.MOCK_OIDC_ISSUER || `http://${host}:${port}`).replace(/\/+$/, "");
const kid = "e2e-key-1";

const { publicKey, privateKey } = crypto.generateKeyPairSync("rsa", {
	modulusLength: 2048,
});
const publicJwk = {
	...publicKey.export({ format: "jwk" }),
	kid,
	alg: "RS256",
	use: "sig",
};

const pendingCodes = new Map();

function base64Url(input) {
	return Buffer.from(input)
		.toString("base64")
		.replace(/\+/g, "-")
		.replace(/\//g, "_")
		.replace(/=+$/g, "");
}

function signIdToken(clientId) {
	const now = Math.floor(Date.now() / 1000);
	const header = { alg: "RS256", typ: "JWT", kid };
	const payload = {
		iss: issuer,
		aud: clientId,
		sub: "e2e-user-1",
		email: "e2e@example.local",
		email_verified: true,
		name: "E2E Tester",
		nickname: "e2e",
		iat: now,
		exp: now + 3600,
	};
	const signingInput = `${base64Url(JSON.stringify(header))}.${base64Url(JSON.stringify(payload))}`;
	const signature = crypto.sign("RSA-SHA256", Buffer.from(signingInput), privateKey);
	return `${signingInput}.${base64Url(signature)}`;
}

function sendJSON(res, status, data) {
	res.writeHead(status, { "Content-Type": "application/json" });
	res.end(JSON.stringify(data));
}

function readBody(req) {
	return new Promise((resolve, reject) => {
		const chunks = [];
		req.on("data", (chunk) => chunks.push(chunk));
		req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
		req.on("error", reject);
	});
}

function extractClientId(req, params) {
	const paramClientId = params.get("client_id");
	if (paramClientId) {
		return paramClientId;
	}
	const authHeader = req.headers.authorization || "";
	if (authHeader.startsWith("Basic ")) {
		const decoded = Buffer.from(authHeader.slice(6), "base64").toString("utf8");
		const sep = decoded.indexOf(":");
		if (sep !== -1) {
			return decodeURIComponent(decoded.slice(0, sep));
		}
	}
	return "e2e-client";
}

function isLocalhostRedirect(rawUrl) {
	try {
		const parsed = new URL(rawUrl);
		return (
			(parsed.protocol === "http:" || parsed.protocol === "https:") &&
			(parsed.hostname === "127.0.0.1" || parsed.hostname === "localhost" || parsed.hostname === host)
		);
	} catch {
		return false;
	}
}

const server = http.createServer(async (req, res) => {
	const reqUrl = new URL(req.url || "/", issuer);
	const pathname = reqUrl.pathname;

	if (req.method === "GET" && pathname === "/healthz") {
		res.writeHead(200, { "Content-Type": "text/plain" });
		res.end("ok\n");
		return;
	}

	if (req.method === "GET" && pathname === "/.well-known/openid-configuration") {
		sendJSON(res, 200, {
			issuer,
			authorization_endpoint: `${issuer}/authorize`,
			token_endpoint: `${issuer}/oauth/token`,
			jwks_uri: `${issuer}/jwks`,
			end_session_endpoint: `${issuer}/oidc/logout`,
			id_token_signing_alg_values_supported: ["RS256"],
			response_types_supported: ["code"],
			subject_types_supported: ["public"],
		});
		return;
	}

	if (req.method === "GET" && pathname === "/jwks") {
		sendJSON(res, 200, { keys: [publicJwk] });
		return;
	}

	if (req.method === "GET" && pathname === "/authorize") {
		const redirectUri = reqUrl.searchParams.get("redirect_uri") || "";
		const state = reqUrl.searchParams.get("state") || "";
		const clientId = reqUrl.searchParams.get("client_id") || "e2e-client";
		if (!redirectUri || !state || !isLocalhostRedirect(redirectUri)) {
			sendJSON(res, 400, { error: "invalid_request" });
			return;
		}
		const code = crypto.randomBytes(16).toString("hex");
		pendingCodes.set(code, {
			clientId,
			redirectUri,
			expiresAt: Date.now() + 60_000,
		});
		const target = new URL(redirectUri);
		target.searchParams.set("code", code);
		target.searchParams.set("state", state);
		res.writeHead(302, { Location: target.toString() });
		res.end();
		return;
	}

	if (req.method === "POST" && pathname === "/oauth/token") {
		const rawBody = await readBody(req);
		const params = new URLSearchParams(rawBody);
		const code = params.get("code") || "";
		const entry = pendingCodes.get(code);
		pendingCodes.delete(code);
		if (!entry || entry.expiresAt < Date.now()) {
			sendJSON(res, 400, { error: "invalid_grant" });
			return;
		}
		const clientId = extractClientId(req, params) || entry.clientId;
		const idToken = signIdToken(clientId);
		sendJSON(res, 200, {
			access_token: `mock-access-${crypto.randomBytes(8).toString("hex")}`,
			token_type: "Bearer",
			expires_in: 3600,
			id_token: idToken,
		});
		return;
	}

	if (req.method === "GET" && pathname === "/oidc/logout") {
		const postLogout = reqUrl.searchParams.get("post_logout_redirect_uri") || "";
		const location = postLogout && isLocalhostRedirect(postLogout) ? postLogout : "/";
		res.writeHead(302, { Location: location });
		res.end();
		return;
	}

	sendJSON(res, 404, { error: "not_found" });
});

server.listen(port, host, () => {
	console.log(`MOCK_OIDC_READY ${issuer}`);
});

function shutdown() {
	server.close(() => process.exit(0));
	setTimeout(() => process.exit(0), 2000).unref();
}

process.on("SIGINT", shutdown);
process.on("SIGTERM", shutdown);
