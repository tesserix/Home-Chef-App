function handler(event) {
  var request = event.request;
  var host = request.headers.host.value.toLowerCase();
  var path = request.uri;
  if (["fe3dr.com", "vendors.fe3dr.com", "delivery.fe3dr.com"].indexOf(host) < 0 ||
      /^(?:\/(?:internal|api|auth|bff|health)(?:\/|$))|\/\.|%2e|%2f|%5c|%25|\\/i.test(path)) {
    return {statusCode: 404, statusDescription: "Not Found"};
  }
  if (host === "fe3dr.com" && /^\/(privacy|support|account-deletion|terms)\/?$/.test(path)) {
    request.uri = "/" + host + path.replace(/\/$/, "") + ".html";
    return request;
  }
  var file = path.indexOf("/assets/") === 0 || /\/[^/]+\.[a-zA-Z0-9]+$/.test(path);
  request.uri = "/" + host + (file ? path : "/index.html");
  return request;
}
