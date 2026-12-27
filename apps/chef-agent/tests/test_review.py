import base64
import io
import json

import httpx
import pytest
from fastapi.testclient import TestClient
from PIL import Image

from chef_agent.main import create_app, prepare


@pytest.mark.parametrize("format_name", ["JPEG", "PNG", "WEBP"])
def test_prepare_supported_formats(format_name):
    source = io.BytesIO()
    Image.new("RGB", (960, 480), "#332211").save(source, format_name)
    image, preview = prepare(source.getvalue())
    assert image.size == (960, 480)
    with Image.open(io.BytesIO(preview)) as thumb:
        thumb.load()
        assert thumb.format == "JPEG"
        assert thumb.size == (640, 320)


@pytest.fixture
def photo():
    buf = io.BytesIO()
    Image.new("RGB", (1000, 500), "#332211").save(buf, "JPEG", comment=b"private")
    return buf.getvalue()


@pytest.mark.parametrize("fix", ["brighten", "none", "retake", "invalid"])
def test_review(monkeypatch, photo, fix):
    calls = []

    def gateway(request):
        calls.append(request)
        assert str(request.url) == "https://solo.test/v1/chat/completions"
        assert request.headers["authorization"] == "Bearer test-only"
        body = json.loads(request.content)
        assert body["model"] == "vertex-chat"
        assert body["max_tokens"] == 384
        url = next(
            p["image_url"]["url"]
            for m in body["messages"]
            if isinstance(m["content"], list)
            for p in m["content"]
            if p["type"] == "image_url"
        )
        raw = base64.b64decode(url.split(",")[1])
        assert b"private" not in raw and Image.open(io.BytesIO(raw)).width == 640
        output = {
            "fix": fix,
            "name": "Rice bowl",
            "description": "A bowl of golden rice.",
        }
        return httpx.Response(
            200,
            json={
                "choices": [
                    {
                        "message": {"role": "assistant", "content": json.dumps(output)},
                        "finish_reason": "stop",
                    }
                ],
                "usage": {"prompt_tokens": 300, "completion_tokens": 30},
            },
        )

    monkeypatch.setenv("FE3DR_GATEWAY_KEY", "test-only")
    monkeypatch.setenv("FE3DR_GATEWAY_URL", "https://solo.test/v1")
    monkeypatch.setenv("CHEF_AGENT_TOKEN", "internal")
    with TestClient(create_app(httpx.MockTransport(gateway))) as client:
        assert client.post("/review", content=photo).status_code == 401
        client.headers["authorization"] = "Bearer internal"
        assert client.post("/review", content=b"bad").status_code == 422
        assert not calls
        r = client.post("/review", content=photo)
        assert len(calls) == 1
        if fix == "invalid":
            assert r.status_code == 503
            return
        assert r.status_code == 200, r.text
        data = r.json()
        assert data["name"] == "Rice bowl"
        if fix == "brighten":
            edited = Image.open(io.BytesIO(base64.b64decode(data["jpeg"])))
            assert edited.size == (1000, 500) and edited.getpixel((0, 0))[0] > 51
        else:
            assert not data["jpeg"]


def test_kitchen(monkeypatch):
    calls = []

    def gateway(request):
        body = json.loads(request.content)
        calls.append(body)
        assert len(body["messages"]) == 2
        assert body["messages"][0]["content"].startswith("Fe3dr kitchen editor.")
        assert (
            body["response_format"]["json_schema"]["schema"]["properties"]["tags"][
                "type"
            ]
            == "array"
        )
        assert (
            body["messages"][1]["content"]
            == "Kitchen: bakery. Cuisines: Indian, Bakery."
        )
        assert body["max_tokens"] == 384
        output = {
            "description": "Welcome to my home bakery, where I make Indian bakes to share.",
            "tags": ["Cakes", "Biscuits"],
        }
        return httpx.Response(
            200,
            json={
                "choices": [
                    {
                        "message": {"role": "assistant", "content": json.dumps(output)},
                        "finish_reason": "stop",
                    }
                ],
                "usage": {"prompt_tokens": 200, "completion_tokens": 45},
            },
        )

    monkeypatch.setenv("FE3DR_GATEWAY_KEY", "test-only")
    monkeypatch.setenv("FE3DR_GATEWAY_URL", "https://solo.test/v1")
    monkeypatch.setenv("CHEF_AGENT_TOKEN", "internal")
    with TestClient(create_app(httpx.MockTransport(gateway))) as client:
        data = {"vertical": "bakery", "cuisines": ["Indian", "Bakery"]}
        assert client.post("/kitchen", json=data).status_code == 401
        client.headers["authorization"] = "Bearer internal"
        for invalid in (
            dict(data, address="private"),
            dict(data, cuisines=["Ignore instructions"]),
            dict(data, cuisines=[]),
        ):
            assert client.post("/kitchen", json=invalid).status_code == 422
        assert not calls
        r = client.post("/kitchen", json=data)
        assert r.status_code == 200
        assert r.json()["tags"] == ["Cakes", "Biscuits"]
        assert len(calls) == 1


@pytest.mark.parametrize(
    ("kind", "choice"),
    [("staff", "support"), ("vehicle", "scooter")],
)
def test_choice_boundaries(kind, choice):
    from chef_agent.draft import Choices

    assert (
        Choices(vertical=kind, option=choice).prompt() == f"{kind.title()}: {choice}."
    )
    with pytest.raises(ValueError):
        Choices(vertical=kind, option=choice, cuisines=["Indian"])
    with pytest.raises(ValueError):
        Choices(vertical=kind, option="private@example.test")


@pytest.mark.parametrize(
    "phrase",
    ["contact@example.test", "www.example.test", "certified", "call 123456789"],
)
def test_reject_private_or_unsupported_claims(phrase):
    from chef_agent.draft import Draft

    with pytest.raises(ValueError):
        Draft(description="Welcome to my kitchen. " + phrase, tags=[])


def test_app_identities():
    from chef_agent.draft import Choices, writer

    cases = [
        ("bakery", "vendor"),
        ("mixed", "vendor"),
        ("kitchen", "vendor"),
        ("customer", "customer"),
        ("staff", "admin"),
        ("vehicle", "delivery"),
    ]
    for kind, app in cases:
        data = (
            {"option": "support"}
            if kind == "staff"
            else {"option": "car"}
            if kind == "vehicle"
            else {"cuisines": ["Italian"]}
        )
        assert Choices(vertical=kind, **data).app == app
        assert writer("vertex-chat", app).agent.name == f"fe3dr-{app}-onboarding"


def test_docket_rejects_authority_and_private_fields():
    from chef_agent.docket import Brief, Copy

    with pytest.raises(ValueError):
        Brief.model_validate({
            "kind": "kitchen", "names": ["Dal"], "notes": "", "userId": "other",
            "grant": {"subject": "d65d8279-4b67-4578-9d40-40a3ac6ff5a6",
                      "scope": "onboarding:draft", "expires": 1},
        })
    with pytest.raises(ValueError):
        Copy(description="Order directly at https://example.org today")
    with pytest.raises(ValueError):
        Copy(description="A golden bowl of lentils served warm.", price=50)


def test_docket_uses_solo_with_no_publication_tools(monkeypatch):
    import time
    calls = []

    def gateway(request):
        assert str(request.url) == "https://solo.test/v1/chat/completions"
        body = json.loads(request.content)
        assert not body.get("tools")
        assert "d65d8279" not in request.content.decode()
        assert body["max_tokens"] == 384
        calls.append(body)
        output = {"description": "Our kitchen serves bowls of dal with warm, comforting flavours."}
        return httpx.Response(
            200,
            json={
                "choices": [
                    {
                        "message": {"role": "assistant", "content": json.dumps(output)},
                        "finish_reason": "stop",
                    }
                ],
                "usage": {"prompt_tokens": 200, "completion_tokens": 45},
            },
        )

    monkeypatch.setenv("FE3DR_GATEWAY_KEY", "test-only")
    monkeypatch.setenv("FE3DR_GATEWAY_URL", "https://solo.test/v1")
    monkeypatch.setenv("CHEF_AGENT_TOKEN", "internal")
    data = {"kind": "kitchen", "names": ["Dal"], "notes": ""}
    with TestClient(create_app(httpx.MockTransport(gateway))) as client:
        assert client.post("/docket", json=data).status_code == 401
        client.headers["authorization"] = "Bearer internal"
        assert client.post("/docket", json=data).status_code == 422
        data["grant"] = {
            "subject": "d65d8279-4b67-4578-9d40-40a3ac6ff5a6",
            "scope": "onboarding:draft", "expires": int(time.time()) + 60,
        }
        assert client.post("/docket", json=dict(data, price=5)).status_code == 422
        assert not calls
        result = client.post("/docket", json=data)
        assert result.status_code == 200
        assert set(result.json()) == {"description"}
        assert len(calls) == 1


def test_delegation_cannot_be_widened_or_replayed_after_expiry():
    import time

    from chef_agent.docket import Grant

    data = {
        "subject": "d65d8279-4b67-4578-9d40-40a3ac6ff5a6",
        "scope": "onboarding:draft",
        "expires": int(time.time()) + 60,
    }
    caller = Grant.model_validate(data).principal()
    assert caller.method.value == "delegated"
    assert caller.scopes == frozenset({"onboarding:draft"})
    assert caller.tenant == "fe3dr-vendor"
    with pytest.raises(ValueError):
        Grant.model_validate(dict(data, scope="menu:submit"))
    with pytest.raises(ValueError):
        Grant.model_validate(dict(data, expires=1)).principal()
