async def test_core_sessions_are_live_and_account_private(paired_application):
    app, clients, root, authority = paired_application
    client, other = clients
    first = (await client.get("/v1/auth/me")).json()["user"]
    second = (await other.get("/v1/auth/me")).json()["user"]
    assert first["id"] != second["id"]
    assert (await client.get("/v1/auth/me", headers={"Host": "evil.test"})).status_code == 403
    assert (await client.get("/_internal/v1/authorization/live")).status_code == 404
    assert (
        await client.post("/v1/auth/logout", headers={"X-CSRF-Token": "wrong"})
    ).status_code == 403
    authority.tokens.pop("alpha-token")
    assert (await client.get("/v1/auth/me")).status_code == 401
    assert (await other.get("/v1/auth/me")).status_code == 200


async def test_old_tickets_cannot_bypass_core_and_state_is_required(application):
    app, client, root = application
    from fpl_galgame.owner_access import create_ticket

    result = await client.post("/v1/app/session", json={"ticket": create_ticket(root)})
    assert result.status_code in {401, 403}
    assert (await client.get("/app-icon.svg")).status_code == 200
    assert (
        (await client.get("/brand/missing-art.png"))
        .headers["content-type"]
        .startswith("image/svg+xml")
    )


async def test_selected_asr_model_uses_live_core_readiness(paired_application):
    from uuid import uuid4

    app, clients, _root, _authority = paired_application
    client = clients[0]
    identity = str(uuid4())
    models = [{"id": identity, "capabilities": ["speech_recognition"]}]

    async def catalog(actor, method, params, **options):
        assert method == "model.options"
        return {"models": models}

    app.state.core.call = catalog
    response = await client.post("/v1/galgame-workshop/projects", json={"title": "ASR readiness"})
    assert response.status_code == 200, response.text
    path = "/v1/galgame-workshop/projects/" + response.json()["id"] + "/assets/asr/settings"
    response = await client.patch(path, json={"expectedRevision": 0, "modelId": identity})
    assert response.status_code == 200, response.text
    assert response.json()["modelReady"] is True
    models.clear()
    response = await client.get(path)
    assert response.status_code == 200 and response.json()["modelReady"] is False
