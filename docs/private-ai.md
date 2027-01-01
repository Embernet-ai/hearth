# Hearth, and Hearth with Private AI

Hearth comes two ways from one image. Pick the one that fits the hardware you have. Both run the same Hearth, and you can change your
mind later.

| | Hearth | Hearth with Private AI |
|---|---|---|
| Needs a GPU | No | Yes, one |
| The assistant | Connect any assistant you already use, or point Hearth at a model server you run | Answers from your own tasks, work orders, documents and chat on a model that runs in your building |
| Image | `ghcr.io/embernet-ai/hearth-community` | The same image |
| Store card | Hearth | Hearth with Private AI |
| Chart | `hearth` | `hearth-private-ai` |

Nothing in either install talks to a cloud model. The assistant has no default endpoint, so it stays off until a model your company
runs is set, and the Assistant page says so.

## Hearth with Private AI

Install it from the Store. It installs Hearth and the Private AI model server together, in one release, and points Hearth's assistant at
the model server for you. The model downloads once when the app first starts, and the assistant answers as soon as it is ready.

With Helm, from the Hearth chart repository:

    helm repo add hearth https://embernet-ai.github.io/hearth/
    helm install hearth hearth/hearth-private-ai -n hearth

Create the Hearth credentials Secret first, as for Hearth. The node needs a GPU that the GPU scheduling app manages. To try it on a node
with no GPU, set `embernet-private-model.gpu.enabled=false`; it runs on the CPU, slowly.

Hearth's own settings go under `hearth:` and the model server's under `embernet-private-model:`.

## Hearth, with your own model

Hearth needs no GPU. To use the assistant inside Hearth, point it at any server that speaks the OpenAI API:

    assistant:
      baseUrl: http://model.example.svc.cluster.local:11434/v1
      model: llama3.1:8b
      apiKeySecret: model-key       # optional, a Secret with the server's key under "key"

Or set the same thing with the environment variables `HEARTH_ASSISTANT_BASE_URL`, `HEARTH_ASSISTANT_MODEL` and
`HEARTH_ASSISTANT_API_KEY`.

## Using it

Open the Assistant page at `/assistant` and ask. The assistant answers with Hearth's own tools, as you: it sees what you are allowed to see
and nothing more. Every call to the model is written to the audit log with who asked and which model answered.

An admin opens **Settings, Assistant model** to see where the model is, and presses **Test the model**: Hearth lists the server's models,
checks yours is there, asks it one short question, and shows the answer and how long it took. The result stays on the page. The first
answer from a model that is loading onto a GPU can take a minute or two.

## Adding Private AI to a Hearth you already run

Install the Private AI model app from the Store into the same namespace, then upgrade Hearth with `assistant.privateAi.enabled=true`.
The chart finds the model server in the namespace by its label, and uses the key Secret the model app made. Turn the setting off to
stop using it.

## More than one Hearth in a namespace

A new Hearth install names its bundled Postgres after its release (`<release>-postgres`), so two installs can share a namespace. An install
made before that keeps its Postgres under the plain name `postgres` for good, because a database volume cannot be renamed: upgrading it
changes nothing about where its data lives. The chart works out which applies from what is already in the namespace.
