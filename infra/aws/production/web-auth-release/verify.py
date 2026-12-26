"""Check public cookie scope without following a redirect or logging OAuth data."""
import http.client
import http.cookies
from urllib.parse import parse_qs, urlsplit

for host in ("vendors.fe3dr.com", "fe3dr.com", "delivery.fe3dr.com"):
    conn = http.client.HTTPSConnection(host, timeout=15)
    conn.request("GET", "/bff/auth/login")
    response = conn.getresponse()
    redirect = urlsplit(response.getheader("Location", ""))
    assert response.status == 302 and redirect.hostname == "login.fe3dr.com", host
    params = parse_qs(redirect.query)
    callback = "/bff/auth/callback"
    assert params["redirect_uri"] == ["https://" + host + callback], host
    name = "__Secure-hc_oidc_" + params["state"][0].split(".", 1)[0]
    cookies = http.cookies.SimpleCookie()
    for header, value in response.getheaders():
        if header.lower() == "set-cookie" and value.startswith(name + "="):
            cookies.load(value)
    assert name in cookies, host
    cookie = cookies[name]
    assert cookie["path"] == callback and not cookie["domain"], host
    assert cookie["secure"] and cookie["httponly"] and cookie["samesite"] == "Lax", host
    conn.close()
    print(host, "state cookie matches public callback")
