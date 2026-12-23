"""Check public authorization redirects without signing in or logging state."""
import http.client
import json
import secrets
import sys
from urllib.parse import urlencode, urlsplit, parse_qs

domain = "login.fe3dr.com"
clients = json.load(sys.stdin)
for platform, app in [("ios", "customer"), ("android", "customer"), ("admin-ios", "admin"), ("vendor-ios", "vendor"), ("delivery-ios","delivery")]:
    providers = ["Google"] if platform == "android" else ["Google", "SignInWithApple"]
    for provider in providers:
        params = dict(client_id=clients[platform], redirect_uri=f"homechef-{app}:/auth/callback",
                      response_type="code", scope="openid email profile", identity_provider=provider,
                      state=secrets.token_urlsafe(32),code_challenge=secrets.token_urlsafe(32),
                      code_challenge_method="S256")
        path = "/oauth2/authorize?" + urlencode(params).replace("+", "%20")
        hosts = [domain]
        if app in ["admin","vendor"] and "--direct" not in sys.argv:
            hosts.insert(0, app + "-login.fe3dr.com")
        for host in hosts:
            conn = http.client.HTTPSConnection(host, timeout=15)
            conn.request("GET",path)
            r = conn.getresponse()
            location = urlsplit(r.getheader("Location",""))
            query = parse_qs(location.query)
            print(platform, provider, host, r.status, location.hostname)
            assert r.status == 302 and location.scheme == "https"
            if host != domain:
                assert location.hostname == domain and location.path == "/oauth2/authorize"
                assert query == parse_qs(urlencode(params))
                path = location.path + "?" + location.query
            else:
                assert location.hostname == {"Google":"accounts.google.com","SignInWithApple":"appleid.apple.com"}[provider]
                assert query["redirect_uri"] == ["https://" + domain + "/oauth2/idpresponse"]
            conn.close()
