## Example LibreTroopers galaxy client for the launcher (Godot 4).
##
## Add it to the scene tree, then:
##
##     var result := await client.join("https://orion.example.net")
##     if not result.ok and result.error == "not_registered":
##         result = await client.register("Player Name", invite_code)
##
## On a galaxy that offers passkeys or sign-in providers, a player can
## sign in through their browser instead, then add this computer's key
## to their account so later logins need no browser:
##
##     result = await client.sign_in_with_browser()
##     if result.ok:
##         await client.add_key_to_account()
##
## Every method returns a Dictionary with "ok": bool. On failure it also
## has "error" (the server's stable error code, or one of this script's
## own: "network", "server_key_changed", "ruleset_hash_mismatch"),
## "message" and, for some codes, "details".
##
## The identity key is an RSA key stored unencrypted in user://. A real
## launcher should let the player export and back it up.
class_name GalaxyClient
extends Node

const KEY_PATH := "user://identity.key"
const PINS_PATH := "user://galaxies.cfg"
const RULESET_DIR := "user://rulesets"
const LOGIN_HEADER := "LibreTroopers login v1"

var base_url := ""
var manifest: Dictionary = {}
var token := ""
var token_expires_at := ""
var player: Dictionary = {}
var ruleset_path := ""

var _crypto := Crypto.new()
var _key: CryptoKey


func _ready() -> void:
	_key = _load_or_create_key()


# --- Identity -------------------------------------------------------------

func _load_or_create_key() -> CryptoKey:
	var key := CryptoKey.new()
	if FileAccess.file_exists(KEY_PATH) and key.load(KEY_PATH) == OK:
		return key
	key = _crypto.generate_rsa(2048)
	key.save(KEY_PATH)
	return key


## The public key as a PEM "PUBLIC KEY" block, which the server expects.
func public_key_pem() -> String:
	return _key.save_to_string(true)


## The key's ID: hex SHA-256 of the public key's DER bytes. An account can
## have several keys; the account's own ID is player["id"].
func fingerprint() -> String:
	var body := ""
	for line in public_key_pem().split("\n", false):
		if not line.begins_with("-----"):
			body += line.strip_edges()
	return _sha256(Marshalls.base64_to_raw(body)).hex_encode()


# --- Joining --------------------------------------------------------------

## Reads the manifest, checks the server key, syncs the ruleset and logs in.
func join(url: String) -> Dictionary:
	base_url = url.strip_edges().trim_suffix("/")
	var r: Dictionary = await _request(HTTPClient.METHOD_GET, "/.well-known/libretroopers.json")
	if r.code != 200:
		return _fail(r)
	manifest = r.json

	var pinned := _check_server_key()
	if not pinned.ok:
		return pinned

	var synced: Dictionary = await sync_ruleset()
	if not synced.ok:
		return synced

	return await login()


## Pins the server key on first join and refuses a changed one afterwards.
## A changed key means the GM lost it, or someone is impersonating the
## galaxy: ask the player before calling accept_new_server_key().
func _check_server_key() -> Dictionary:
	var pins := ConfigFile.new()
	pins.load(PINS_PATH)  # A missing file just means no pins yet.
	var pinned: String = pins.get_value("server_keys", base_url, "")
	if pinned == "":
		accept_new_server_key()
	elif pinned != manifest["server_key"]:
		return {"ok": false, "error": "server_key_changed",
			"message": "This galaxy's server key has changed since you last joined.",
			"details": {"pinned": pinned, "offered": manifest["server_key"]}}
	return {"ok": true}


func accept_new_server_key() -> void:
	var pins := ConfigFile.new()
	pins.load(PINS_PATH)
	pins.set_value("server_keys", base_url, manifest["server_key"])
	pins.save(PINS_PATH)


## Downloads the ruleset if this exact version isn't cached, and checks its hash.
func sync_ruleset() -> Dictionary:
	var info: Dictionary = manifest["ruleset"]
	var sha: String = info["sha256"]
	ruleset_path = "%s/%s.zip" % [RULESET_DIR, sha]
	if FileAccess.file_exists(ruleset_path):
		return {"ok": true, "path": ruleset_path}

	var r: Dictionary = await _request(HTTPClient.METHOD_GET, info["url"], null, false)
	if r.code != 200:
		return _fail(r)
	var bytes: PackedByteArray = r.body
	if _sha256(bytes).hex_encode() != sha:
		return {"ok": false, "error": "ruleset_hash_mismatch",
			"message": "The downloaded ruleset doesn't match the galaxy's manifest."}

	DirAccess.make_dir_recursive_absolute(RULESET_DIR)
	var f := FileAccess.open(ruleset_path, FileAccess.WRITE)
	if f == null:
		return {"ok": false, "error": "io", "message": error_string(FileAccess.get_open_error())}
	f.store_buffer(bytes)
	f.close()
	return {"ok": true, "path": ruleset_path}


# --- Login and registration -----------------------------------------------

## Logs in. Fails with "not_registered" (details.registration gives the
## mode), "pending_approval" or "banned" among others.
func login() -> Dictionary:
	var s: Dictionary = await _signed()
	if not s.ok:
		return s
	var r: Dictionary = await _request(HTTPClient.METHOD_POST, "/api/v1/auth/verify", s.body)
	if r.code == 200:
		_set_session(r.json)
		return {"ok": true}
	return _fail(r)


## Creates an account. In "approval" mode it fails with "pending_approval"
## until a GM approves it; then call login() again.
func register(player_name: String, invite_code := "") -> Dictionary:
	var s: Dictionary = await _signed()
	if not s.ok:
		return s
	var body: Dictionary = s.body
	body["name"] = player_name
	if invite_code != "":
		body["invite_code"] = invite_code
	var r: Dictionary = await _request(HTTPClient.METHOD_POST, "/api/v1/auth/register", body)
	match r.code:
		200:
			_set_session(r.json)
			return {"ok": true}
		202:
			return {"ok": false, "error": "pending_approval",
				"message": "Your account is waiting for a GM to approve it."}
	return _fail(r)


## Signs in through the galaxy's website, where the player can use a
## passkey or a sign-in provider the GM set up (manifest auth.passkeys and
## auth.providers). Opens the browser and waits for it to come back to a
## port on this computer. Fails with "timeout" if the player gives up.
func sign_in_with_browser(timeout_sec := 300.0) -> Dictionary:
	var server := TCPServer.new()
	if server.listen(0, "127.0.0.1") != OK:
		return {"ok": false, "error": "network", "message": "could not listen on a local port"}
	var verifier := _base64url(_crypto.generate_random_bytes(32))
	var state := _crypto.generate_random_bytes(16).hex_encode()
	var redirect := "http://127.0.0.1:%d/callback" % server.get_local_port()
	var page: String = manifest.get("auth", {}).get("browser_login", "/login")
	OS.shell_open("%s%s?redirect_uri=%s&code_challenge=%s&state=%s" % [
		base_url, page, redirect.uri_encode(),
		_base64url(_sha256(verifier.to_ascii_buffer())), state])

	var params := {}
	var deadline := Time.get_ticks_msec() + int(timeout_sec * 1000)
	while params.is_empty():
		if Time.get_ticks_msec() > deadline:
			server.stop()
			return {"ok": false, "error": "timeout", "message": "The browser sign-in wasn't finished."}
		await get_tree().process_frame
		if server.is_connection_available():
			params = await _read_callback(server.take_connection())
	server.stop()

	if params.get("state", "") != state:
		return {"ok": false, "error": "invalid_state", "message": "The browser answered for another sign-in."}
	var r: Dictionary = await _request(HTTPClient.METHOD_POST, "/api/v1/auth/token",
		{"code": params.get("code", ""), "code_verifier": verifier})
	if r.code == 200:
		_set_session(r.json)
		return {"ok": true}
	return _fail(r)


## Adds this computer's key to the signed-in account, so login() works
## from now on. With replace, the account's other keys are removed and
## its other sessions end (for a player whose old key was lost or stolen).
## Fails with "key_in_use" if the key already belongs to another account.
func add_key_to_account(replace := false) -> Dictionary:
	var s: Dictionary = await _signed()
	if not s.ok:
		return s
	var body: Dictionary = s.body
	body["replace"] = replace
	var r: Dictionary = await _request(HTTPClient.METHOD_POST, "/api/v1/me/keys", body)
	if r.code == 200:
		return {"ok": true}
	return _fail(r)


## Reads the browser's request to the loopback port and answers it.
## Returns its query parameters, or {} for anything else (a favicon).
func _read_callback(conn: StreamPeerTCP) -> Dictionary:
	var request := ""
	var deadline := Time.get_ticks_msec() + 5000
	while not request.contains("\r\n\r\n") and Time.get_ticks_msec() < deadline:
		conn.poll()
		var n := conn.get_available_bytes()
		if n > 0:
			request += conn.get_utf8_string(n)
		elif conn.get_status() != StreamPeerTCP.STATUS_CONNECTED:
			break
		else:
			await get_tree().process_frame
	var target := request.get_slice("\r\n", 0).get_slice(" ", 1)
	var params := {}
	if target.begins_with("/callback?"):
		for pair in target.get_slice("?", 1).split("&", false):
			params[pair.get_slice("=", 0).uri_decode()] = pair.get_slice("=", 1).uri_decode()
	var html := "<!doctype html><title>Signed in</title><p>You can close this tab and go back to the launcher.</p>"
	if params.is_empty():
		html = "<!doctype html><title>Not found</title>"
	var status := "200 OK" if not params.is_empty() else "404 Not Found"
	var bytes := html.to_utf8_buffer()
	conn.put_data(("HTTP/1.1 %s\r\nContent-Type: text/html; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n" % [status, bytes.size()]).to_utf8_buffer())
	conn.put_data(bytes)
	conn.disconnect_from_host()
	return params


func logout() -> void:
	if token != "":
		await _request(HTTPClient.METHOD_POST, "/api/v1/auth/logout")
	token = ""
	player = {}


## Requests a challenge and signs the login message. Each challenge works
## once, so every login or registration attempt needs a new one.
func _signed() -> Dictionary:
	var r: Dictionary = await _request(HTTPClient.METHOD_POST, "/api/v1/auth/challenge",
		{"public_key": public_key_pem()})
	if r.code != 200:
		return _fail(r)
	var nonce: String = r.json["nonce"]
	var ts := int(Time.get_unix_time_from_system())
	var message := "%s\nserver_key: %s\nnonce: %s\ntimestamp: %d" % [
		LOGIN_HEADER, manifest["server_key"], nonce, ts]
	# RSA: PKCS #1 v1.5 signature over the SHA-256 of the message.
	var signature := _crypto.sign(HashingContext.HASH_SHA256, _sha256(message.to_utf8_buffer()), _key)
	return {"ok": true, "body": {
		"nonce": nonce,
		"timestamp": ts,
		"signature": Marshalls.raw_to_base64(signature),
	}}


func _set_session(session: Dictionary) -> void:
	token = session["token"]
	token_expires_at = session["expires_at"]
	player = session["player"]


# --- Reading the galaxy ---------------------------------------------------

## The logged-in player's profile. Fails with "unauthorized" when the
## session has expired: call login() again.
func get_me() -> Dictionary:
	var r: Dictionary = await _request(HTTPClient.METHOD_GET, "/api/v1/me")
	if r.code != 200:
		return _fail(r)
	player = r.json
	return {"ok": true, "player": player}


## The whole war state. It changes once per turn: war.next_tick_at says
## when the next is due (war.turn_hours apart), so poll no more often
## than that.
func get_war() -> Dictionary:
	var r: Dictionary = await _request(HTTPClient.METHOD_GET, "/api/v1/war")
	if r.code != 200:
		return _fail(r)
	return {"ok": true, "war": r.json}


## A planet's liberation history, for charts. Times are RFC 3339 strings.
func get_history(planet_id: String, from := "", to := "") -> Dictionary:
	var query := "?planet=" + planet_id.uri_encode()
	if from != "":
		query += "&from=" + from.uri_encode()
	if to != "":
		query += "&to=" + to.uri_encode()
	var r: Dictionary = await _request(HTTPClient.METHOD_GET, "/api/v1/war/history" + query)
	if r.code != 200:
		return _fail(r)
	return {"ok": true, "history": r.json}


# --- Plumbing -------------------------------------------------------------

## Sends one request. Returns {"code", "body", "json"}; code 0 means the
## request never got an HTTP answer.
func _request(method: HTTPClient.Method, path: String, body: Variant = null, parse_json := true) -> Dictionary:
	var http := HTTPRequest.new()
	add_child(http)
	var headers := PackedStringArray(["Accept: application/json"])
	var data := ""
	if body != null:
		headers.append("Content-Type: application/json")
		data = JSON.stringify(body)
	if token != "":
		headers.append("Authorization: Bearer " + token)

	var err := http.request(base_url + path, headers, method, data)
	if err != OK:
		http.queue_free()
		return {"code": 0, "body": PackedByteArray(), "json": null,
			"network_error": "could not send request: " + error_string(err)}
	var res: Array = await http.request_completed
	http.queue_free()

	var out := {"code": res[1], "body": res[3], "json": null}
	if res[0] != HTTPRequest.RESULT_SUCCESS:
		out["code"] = 0
		out["network_error"] = "request failed (HTTPRequest result %d)" % res[0]
		return out
	if parse_json:
		var bytes: PackedByteArray = res[3]
		if bytes.size() > 0:
			out["json"] = JSON.parse_string(bytes.get_string_from_utf8())
	return out


func _fail(r: Dictionary) -> Dictionary:
	if r.code == 0:
		return {"ok": false, "error": "network", "message": r.get("network_error", "network error")}
	var json = r.json
	if json is Dictionary and json.has("error"):
		return {"ok": false, "error": json["error"], "message": json.get("message", ""),
			"details": json.get("details", {}), "status": r.code}
	return {"ok": false, "error": "http_%d" % r.code, "message": "unexpected response", "status": r.code}


static func _base64url(data: PackedByteArray) -> String:
	return Marshalls.raw_to_base64(data).replace("+", "-").replace("/", "_").trim_suffix("=").trim_suffix("=")


static func _sha256(data: PackedByteArray) -> PackedByteArray:
	var ctx := HashingContext.new()
	ctx.start(HashingContext.HASH_SHA256)
	ctx.update(data)
	return ctx.finish()
