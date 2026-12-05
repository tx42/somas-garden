import assert from "node:assert/strict";

const entry =
  "package main\nfunc Decide(v View) Action { return Action{Harvest: gather()} }";
const helpers = [
  ["gather.go", "package main\nfunc gather() int { return reserve() + 1 }\n"],
  ["reserve.go", "package main\nfunc reserve() int { return 2 }\n"],
];
const upload = ([name, content]) => ({
  name,
  mimeType: "text/plain",
  buffer: Buffer.from(content),
});

// Runs only with the disposable local server. Each save must compile the complete package.
export async function checkPrivateGo(browser, origin) {
  const page = await browser.newPage();
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const setup = page.locator("#setup-dialog");
  const editor = page.locator("#strategy-dialog");
  const strategiesURL = `${origin}/api/society/strategies`;
  const waitForSource = (source) =>
    page.waitForFunction(
      (expected) => document.querySelector("#go-source")?.value === expected,
      source,
    );
  async function save() {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) => r.url() === strategiesURL && r.request().method() === "POST",
        { timeout: 90000 },
      ),
      editor.locator("#save-strategy").click(),
    ]);
    assert.equal(response.status(), 201, await response.text());
    await editor.waitFor({ state: "hidden" });
    return response.json();
  }
  async function reopen(saved) {
    const [response] = await Promise.all([
      page.waitForResponse(
        (r) =>
          r.url() === `${strategiesURL}/${saved.id}` && r.request().method() === "GET",
      ),
      setup.locator('[data-edit-team="0"]').click(),
    ]);
    assert.equal(response.status(), 200, await response.text());
    assert.deepEqual(await response.json(), saved);
    await waitForSource(saved.source);
  }
  try {
    await page.goto(origin);
    await setup.locator('[data-stab="teams"]').click();
    await setup.locator('[data-edit-team="0"]').click();
    await editor.locator('[data-mode="go"]').click();
    await editor
      .locator("#go-file")
      .setInputFiles([
        upload(helpers[1]),
        upload(["agent.go", entry]),
        upload(helpers[0]),
      ]);
    await waitForSource(entry);
    const original = await save();
    assert.equal(original.source, entry);
    assert.deepEqual(original.files, helpers);

    await reopen(original);
    const helperSummary = await editor.locator("#go-helpers").textContent();
    for (const [name] of helpers) assert.ok(helperSummary.includes(name));
    const edited = entry.replace("Harvest: gather()", "Harvest: gather() + 2");
    await editor.locator("#go-source").fill(edited);
    const revised = await save();
    assert.notEqual(revised.id, original.id);
    assert.equal(revised.source, edited);
    assert.deepEqual(revised.files, helpers);

    await reopen(revised);
    const solo = "package main\nfunc Decide(v View) Action { return Action{Harvest: 1} }";
    await editor.locator("#go-file").setInputFiles(upload(["solo.go", solo]));
    await waitForSource(solo);
    const single = await save();
    assert.equal(single.source, solo);
    assert.deepEqual(single.files ?? [], []);
    const prior = await page.request.get(`${strategiesURL}/${revised.id}`);
    assert.equal(prior.status(), 200);
    assert.deepEqual(await prior.json(), revised);
    assert.deepEqual(errors, []);
  } finally {
    await page.close();
  }
}
