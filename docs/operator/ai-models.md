# The installation's AI models, regions and currency

An administrator of a customer chooses which model does an AI job, and in which region AI may run ([ADR-012](../adr/ADR-012-ai-in-workflows.md) D7; TICK-1350). What they can choose from is in one YAML file that you, the operator, write. The file is optional: without it a customer can only use a model at its own provider, with no region and no price.

## Set it up

1. Write the file, for example `ai.yaml`:

   ```yaml
   currency: EUR
   regions: [eu-central, us-east]
   installation_models:
     - name: standard
       region: eu-central
       address: http://vllm.internal:8000/v1
       model: qwen3-32b
       price_input_micros: 400000
       price_output_micros: 1200000
   ```

2. Mount it read-only into **both** `nava-core` and `nava-worker`, and set `NAVA_AI_CONFIG_FILE` to its path in both. **They must read the same file:** `nava-core` decides what can be saved, `nava-worker` what can run.
3. Restart both. The file is read once, at the start.

If the file is missing or has a wrong entry, the service doesn't start. The error names the setting and every wrong entry, for example `installation_models[1].name: is used twice`. For a file that isn't valid YAML, or has an unknown field, it names the line. It never shows what you wrote in the file.

## The entries

| Entry | Rule |
|---|---|
| `currency` | One ISO 4217 code for every price of this installation, such as `EUR`. Without it nobody can enter a price |
| `regions` | Where models run: 1 to 63 of `a-z`, `0-9` and `-`, each once. Customers see the names as they are |
| `installation_models[].name` | 1 to 63 of `a-z`, `0-9`, `.`, `_` and `-`, each once |
| `region` | Optional; one of `regions`. Without it, a customer that limits AI to a region can't use the model |
| `address` | The OpenAI-compatible API root, `http` or `https`, also in your own network. A port, if any, is 1 to 65535. No credentials, query or fragment. There is no entry for a key yet |
| `model` | The provider's own name for the model |
| `price_input_micros`, `price_output_micros` | Both or neither: millionths of `currency` per million tokens, a whole number from 0 to 1000000000. `400000` is 0.40; writing `0.40` stops the start. Left out is unknown, `0` is free |

## Before you choose a name

- **Every customer sees every name** and its region. Never put a customer's name, or anything that points to one, in it. Customers never see the address, the provider's model name or your price.
- **Give a different model a new name.** Saved settings and running AI work are tied to the name. If you put another model behind an old name, running work changes model without anyone knowing.

## Change or remove an entry

- **Removing a model, or changing its region,** stops every customer that uses it: a run is refused, and never moved to another model. The customer has to save a model again.
- **Removing a region** doesn't change what customers saved. A customer that limits AI to that region keeps the limit, can still switch AI off, and can't choose the region again.
- **Changing the currency** changes no stored price: a customer's 400000 now means 0.40 of the new currency. Ask customers to enter their prices again.

## What we don't check

The region of a customer's own provider is declared by the customer's administrator. The platform compares it with the customer's limit, but doesn't verify where the provider really runs.
