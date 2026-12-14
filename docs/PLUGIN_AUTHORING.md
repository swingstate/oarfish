# Writing a plugin for Oarfish

- Status: **A guide, not normative.** [ADR 0015](adr/0015-plugin-system.md) and [`PLUGIN_CONTRACT.md`](PLUGIN_CONTRACT.md) are the rules (both accepted, D-C121). G8.1 built the foundations, G8.2 the root side, and G8.3 the plugin host in the service, protocol 1 as built, the SDK and the renderer ([amendment A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented), D-C124). This guide is corrected against that code; it is no longer a draft. External plugins stay disabled (section 10).
- This guide points to the two documents above and does not repeat them. Where it differs from them, they are right.

## 1. What a plugin is

A plugin is an optional part of Oarfish for one subject, for example a mesh VPN or a container engine. It consists of:

| Part | What it is | Where it is defined |
|---|---|---|
| A manifest | One JSON file: who the plugin is, where it runs, which capabilities it asks for, what it touches on the host, where it contributes | ADR 0015 P3 |
| A program | One unprivileged process, started on demand, that answers requests of the core and exits when idle | ADR 0015 P1 |
| Locale files | Every text, in German and English with identical keys | Contract section 5 |
| Nothing else | No script, style, HTML, unit file, installer step or configuration file a person edits | Contract sections 8 and 9 |

A plugin is **not** a way to run code as root, to add a privileged operation, to change how Oarfish looks or to replace a function of the core. If your idea needs one of these, it is a change of the core and starts with a design stop.

## 2. Before you write anything

Answer these on paper; a design stop of a first-party plugin (as G9.0 for Tailscale) answers them in an ADR.

1. **What does the person want to do,** in the words of a task and not of a tool (specification 7.1)?
2. **Which extension points serve it** (contract section 2)? Prefer a section in the core page where the person already looks over a page of your own.
3. **What may already be on the host,** and how do you tell (ADR 0015 P10)? What do you show when it is there and Oarfish did not set it up?
4. **Which capabilities do you need,** and is there an operation for each? A missing operation is work at the root side, with its own review and a signed component update; a plugin cannot bring one.
5. **What does every action change on the host,** and how is it undone?
6. **Can every step be done in the GUI** (contract section 9)?

## 3. The manifest

The members and their rules are in ADR 0015 P3; the decoder is strict, and an unknown member makes the manifest invalid. Every member is required; an empty list is written as `[]`. The manifest of the example plugin `probe` contributes at every extension point; it is in `backend/internal/plugin/manifest/builtin/probe/manifest.json` (the core embeds the manifests of the plugins of its build there and never imports a plugin's code), and a test keeps the copy below equal to that file:

```json
{
  "manifest_schema": 1,
  "id": "probe",
  "version": "0.2.0",
  "publisher": "first_party",
  "name_key": "plg.probe.name",
  "summary_key": "plg.probe.summary",
  "api": {
    "contract_min": 1,
    "contract_max": 1,
    "contract_revision_min": 1,
    "plugin_protocol_min": 1,
    "plugin_protocol_max": 1
  },
  "platforms": {
    "arch": [
      "arm64"
    ],
    "os_adapters": [
      "raspberry_pi_os",
      "ubuntu",
      "debian_family"
    ],
    "boards": [
      "*"
    ],
    "requires": [
      "systemd"
    ]
  },
  "capabilities": [
    {
      "id": "system.read",
      "reason_key": "plg.probe.why.system_read"
    }
  ],
  "system_packages": [],
  "host": {
    "software": [],
    "touches": []
  },
  "effects": [],
  "contributions": [
    {
      "point": "page",
      "group": "system",
      "view": "start"
    },
    {
      "point": "section",
      "page": "device",
      "view": "device"
    },
    {
      "point": "dashboard.card",
      "view": "card"
    },
    {
      "point": "settings.section",
      "view": "settings"
    },
    {
      "point": "provider",
      "contract": "diagnostic.probe",
      "contract_version": 1
    },
    {
      "point": "object.action",
      "object": "service",
      "label_key": "plg.probe.action.service",
      "view": "service"
    },
    {
      "point": "object.action",
      "object": "network.interface",
      "label_key": "plg.probe.action.interface",
      "view": "interface"
    }
  ],
  "texts": {
    "de": "de.json",
    "en": "en.json"
  },
  "sandbox": "none",
  "state": {
    "max_bytes": 4096
  },
  "removal": {
    "keeps_system_packages": true
  }
}
```

The decoder is the package `backend/internal/plugin/manifest`. It reads the manifest and the two locale files and refuses with a typed code: one code per rule, for example `unknown_member`, `member_case`, `missing_member`, `wrong_type`, `id_invalid`, `id_reserved_form`, `contract_unsupported`, `protocol_unsupported`, `capability_unknown`, `capability_forbidden`, `platform_board_unknown`, `contribution_shape`, `contribution_limit`, `contribution_needs`, `locale_key_missing` or `locale_invalid`; the full list is `AllCodes` in `codes.go`. A schema, contract or protocol outside what this Oarfish supports is refused as incompatible, not as broken (`Incompatible`). The locale files are flat objects of strings, at most 64 KiB, with the same keys in both languages, and every key the manifest names must be in both.

Remember: the manifest is a request. What the plugin may really do is the smaller of what the manifest asks, what the root side allows for this plugin (its ceiling), and what the person granted.

## 4. The protocol

Protocol 1 is fixed as built by G8.3 (D-C124 item 5; ADR 0015 [amendment A5](adr/0015-plugin-system.md#amendment-a5-g83-as-implemented)). In short:

- The core starts your program when a page needs it, never at its own start and never without a viewer or an action. Your program gets one connected stream to the core as descriptor 3 (`LISTEN_FDS=1`) and opens nothing itself: no socket, no port, no file outside its state directory (`$STATE_DIRECTORY`).
- The core sends one request at a time: a `view` (describe this contribution), an `action` (the person clicked) or a `provider` request (contract section 11).
- While you answer, you may ask the core for data or for an operation with a `call`: by name, with typed arguments. The core checks your granted capabilities and, for a privileged operation, asks the root side for you with the member `plugin`. During a `view` every changing call is refused with `not_in_action`.
- You end with one `result`: for a view or an action, a list of elements (contract section 3); for a provider request, the typed data of the contract.
- You have no timer and no background work. When nothing has asked for 120 s, exit with success; the SDK does this. Keep nothing in memory that you cannot read again.
- Everything has a limit (contract section 12). An answer over a limit is dropped as a whole, not cut.

The messages, one JSON object per line, decoded strictly (an unknown member makes the line invalid):

| From | `type` | Members |
|---|---|---|
| Plugin | `hello` | `plugin` (your id), `protocol` (1); the first line, within 3 s of the start |
| Core | `view` | `cid`, `point`, `view`, `args` (for the view of an object action: `object` and `ref`; for a page: `cursor` when the person asks for the next part) |
| Core | `action` | `cid`, `point` (where the person started it), `name`, `args` (strings, at most 16, each at most 1024 characters) |
| Core | `provider` | `cid`, `contract`, `request`, `args` |
| Plugin | `call` | `cid`, `seq` (1 to 4), `name`, `args` |
| Core | `answer` | `cid`, `seq`, `ok`, then `data` (an object of at most 48 KiB) or `code` |
| Plugin | `result` | `cid`, `ok`, then `elements` (view, action), `data` (provider) or `code` |

- **Time.** A page view has 5 s, every other point 3 s, an action 10 s. A result that does not come in time ends the session; the core stops your unit and counts a failure. Three failures in 10 minutes set your plugin to `failed`, and the core starts it again only after the person chose "Erneut versuchen" or the core restarted.
- **Size.** A line is at most 64 KiB; a result at most 256 KiB, 16 KiB in a section and 2 KiB on a dashboard card (contract C-7). The SDK refuses to send a larger one and answers `answer_too_large` instead.
- **Calls.** At most 4 per request; a fifth call ends the session. At most 1 of them is privileged; a second privileged call is refused with `call_limit`, and the session stays.
- **What breaks the session.** A line that is not JSON, a message of an unknown type, a `result` with another `cid`, a `call` out of sequence, a fifth call, or a line over the limit. An answer that is well-formed but breaks the contract (an unknown element, a key that is not in your locale files, a limit) is invalid as a whole: nothing of it is shown, and it counts as a failure; the session stays.
- **What you never receive:** a grant, a token, a cookie, the person's session or a socket of the root side. Your `result` with `ok: false` and a `code` shows the core's error state; your code is never shown.

The SDK is the Go package `backend/internal/plugin/sdk`. It handles the stream, the limits and the idle exit, so that a plugin is a set of handler functions: `Serve` runs the session, `Exchange.Call` makes a call, `Inherited` takes the stream the unit hands over, and the element builders (`Text`, `TextP`, `TextData`, `Status`, `KeyValue`, `Table`, `Meter`, `Notice`, `Empty`, `Group`, `Action`, `Form`, `Plan`, `Progress`, `Output`, `ValueCopy`, `LinkExternal`, `LinkPage`, `LinkView`) build a result that `Validate` checks against the contract before it is sent. A first-party plugin runs inside the `oarfish` binary in its plugin mode (`oarfish plugin <id>`); any language that builds one static program for `linux/arm64` could speak the protocol, and no runtime may be needed on the device (AGENT_RULES 3.10).

## 5. Views: describe, do not draw

You describe a view with elements such as `status`, `key_value`, `table`, `action`, `form` and `progress`; Oarfish draws them with its own components. You choose content and order, never colour, size or layout. This is why a plugin looks native and stays accessible without work of its own (contract section 10).

- Every label is a key of your locale files. Values that come from the host (a peer name, a container name) are data: plain text, bounded, shown as text.
- A confirmation dialog is the core's. Its level comes from the operation your action uses, not from you (contract section 4).
- If the elements cannot express your view, first ask for a new element (contract 2.7 and 13). An exception compiled into the core (contract section 15) is the last resort and is not open to external plugins.

## 6. Capabilities

A plugin has none by default (AGENT_RULES 5.7). You declare each one with a reason the person can read; the person grants them in the installation dialog; the root side checks each privileged operation against the grant and against the ceiling for your plugin (ADR 0015 P4). Ask for the narrowest that serves the task: `package.install:<ref>` names one package ref, `service.control:<unit>` one unit. A capability you declare and never use is a finding in review.

## 7. Host awareness

The device is not yours. Before your plugin acts (ADR 0015 P10, contract section 7):

- Read what is there through the host inventory, not by probing.
- Show the state of what you deal with: not installed, already present and not set up by Oarfish, present and operated by Oarfish, set up by Oarfish, changed outside.
- Operate a foreign installation only after the person confirmed the dialog that names it. Never remove or reconfigure it.
- Show a plan before a change, and accept a refusal of the root side as final.
- Name in the manifest every kind of host object you may touch.

## 8. Testing

- **The manifest:** decodes with `manifest.Decode` against the product vocabulary; every key exists in both locale files. `probe_test.go` is an example.
- **Every view:** against the renderer, in both languages, with the smallest and the largest data your limits allow, with unknown and missing values, with hostile strings as data.
- **Every action:** the success path, each refusal code with its sentence, and a failure in the middle; the state is read again afterwards (specification 7.4).
- **Host states:** each of the five states of section 7 with a fixture, and an `unknown` fact.
- **Failure:** your program crashing, hanging and answering too slowly, with the core page still complete (contract section 6).
- **Nothing is Verified** before it ran on a physical device, and the report says which checks were not made (AGENT_RULES 7).

## 9. How a first-party plugin is added today

"Today" means: once G8 is built as decided. A first-party plugin is part of the Oarfish repository and release.

1. A design stop with its ADR (questions of section 2), accepted by the owner.
2. Root side, if needed: the operations in the catalogue, the entry in the package table and in the software table, the plugin's ceiling and sandbox profile. This is a component update that the owner signs offline.
3. The plugin package with its manifest, locale files and handlers, built into the release (ADR 0015 P2); the tests of section 8.
4. A release and a check on the reference device.

## 10. What changes for external plugins later

External plugins are disabled in the MVP (ORB-PLG-005, D-C43), and nothing for them is built in G8. ADR 0015 P11 keeps the path open. As far as it is foreseeable:

- **The same:** the manifest, the protocol, the contract, the element set, the capabilities, the host-awareness rules.
- **Different:** an id of the form `<publisher>.<name>`; your own static program instead of code in the Oarfish release; a signed entry in a catalogue that the owner curates, with your plugin's ceiling and the id of a sandbox profile; installation and update as a separate signed artifact; your publisher name on every dialog and contribution.
- **Never for an external plugin:** a new privileged operation, a root-equivalent capability without a decision, a view compiled into the core, a sandbox of your own design.
