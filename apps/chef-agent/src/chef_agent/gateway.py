"""Use a per-workload Cognito machine token on the private Fe3dr ADK provider."""

import asyncio
import json
import os
import time

import httpx

TOKEN_URL = (
    "https://tesserix-platform-agents.auth.ap-south-1.amazoncognito.com/oauth2/token"
)


class GatewayTransport(httpx.AsyncBaseTransport):
    def __init__(self, inner: httpx.AsyncBaseTransport | None = None):
        self.inner = inner or httpx.AsyncHTTPTransport()
        self.lock = asyncio.Lock()
        self.token = ""
        self.expiry = 0.0

    async def access_token(self) -> str:
        async with self.lock:
            if self.expiry > time.monotonic():
                return self.token
            async with httpx.AsyncClient(timeout=4) as client:
                response = await client.post(
                    TOKEN_URL,
                    auth=(
                        os.environ["FE3DR_CLIENT_ID"],
                        os.environ["FE3DR_CLIENT_SECRET"],
                    ),
                    data={
                        "grant_type": "client_credentials",
                        "scope": "agentgateway/invoke",
                    },
                )
                response.raise_for_status()
                payload = response.json()
            if (
                not isinstance(payload.get("access_token"), str)
                or not payload["access_token"]
            ):
                raise ValueError("Missing gateway authorization")
            self.token = payload["access_token"]
            self.expiry = time.monotonic() + min(
                1700, int(payload.get("expires_in", 300)) - 60
            )
            return self.token

    async def handle_async_request(self, request: httpx.Request) -> httpx.Response:
        # ADK 0.54.1 applies its output budget internally. Solo also requires
        # an explicit wire limit. Do not change the model or schema.
        body = json.loads(request.content)
        body["max_tokens"] = 384
        headers = request.headers.copy()
        headers.pop("content-length", None)
        if os.getenv("FE3DR_CLIENT_ID"):
            if (
                str(request.url)
                != "https://agentgateway.tesserix.app/v1/chat/completions"
            ):
                raise ValueError("Unexpected gateway")
            headers["authorization"] = "Bearer " + await self.access_token()
        wire = httpx.Request(
            request.method,
            request.url,
            json=body,
            headers=headers,
            extensions=request.extensions,
        )
        response = await self.inner.handle_async_request(wire)
        if response.status_code == 401:
            self.expiry = 0
        return response

    async def aclose(self) -> None:
        await self.inner.aclose()
