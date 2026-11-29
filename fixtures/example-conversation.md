# Fictional transcript scenario

This is invented input for evaluating an external agent using horizon's ordinary tools. It is not a real conversation and conveys no real authorization. The baseline is [demo-seed.json](demo-seed.json). A test operator supplies this file to an agent and explicitly authorizes mutations to a disposable demo instance.

The product must not include a parser, upload feature, or prompt specialized for this file. The agent is responsible for interpretation. Automated tests can replay an explicitly documented expected tool sequence, but that tests the protocol rather than language understanding.

## Scenario A — Revising direction

Source locator for the exercise: https://example.invalid/horizon-demo/conversations/direction-change. These section labels can serve as source locators. The external URI is deliberately unavailable.

### A1 — Current context

**Person:** I'm coming back to Steading after a break. Remind me what we were trying to achieve with adoption.

**Assistant:** The demo record says ten independent external users, with a hosted starting point selected as the strategy. There's a two-million-token declared limit on the adoption commitment. The fictional evidence reports two users so far.

**Person:** Right. I want to change that objective. For this trial, let's aim for three independently operated deployments, not ten individual users. Keep the end-of-January date. One successful deployment should mean someone can follow the instructions and operate it without me doing the setup.

### A2 — Strategy and investment

**Person:** Select the self-hosting strategy. The hosted entry point can remain an alternative, but it is not the selected approach for this objective.

**Assistant:** Should the adoption investment follow the new approach?

**Person:** Yes. Update the existing adoption commitment to target self-hosting, keep its existing token limit, and preserve why it changed. That's my direction for this exercise. Update horizon only; don't create, pause, or reprioritize any work in skift.

**Assistant:** The earlier observation about two users will still be available, but it does not establish two successful deployments under the revised criteria.

**Person:** Exactly. Don't translate it into progress against the new objective.

### A3 — A standing responsibility

**Person:** Keeping the household records recoverable still matters. It isn't something we're abandoning because adoption moved up. The later restore check already says one collection is unverified on the new device. Leave that condition and its evidence intact.

### A4 — A possible connection

**Person:** I still think a printed weekly digest of current direction could be fascinating. Maybe reading these research briefs on paper could tell us something about the interface.

**Assistant:** Would you like that promoted into an objective?

**Person:** No, keep it as a possibility. Add the connection to the direction inquiry if it helps. I'm interested in it, but I'm not allocating resources or asking anyone to build it.

### A5 — Learning

**Person:** One thing I did notice: a large overview with every idea on it makes it harder for me to see what I'm currently trying to achieve. An area-scoped view of current outcomes seems more useful for that moment. That isn't a reason to delete the ideas.

**Assistant:** I'll add that as an observation to the inquiry about representing exploration and direction, with this conversation as its source.

### A6 — Tentative writing thought

**Person:** The architecture narrative could eventually be useful for my writing as well as the community. It already exists in both areas, right? Leave its proposed status alone; I haven't decided to invest in writing it.

**Assistant:** Yes. Its area-specific placement can differ while it remains one outcome.

### A7 — A joke

**Person:** At this rate we should buy an island and let the agents run a research institute.

**Assistant:** A strong aesthetic direction.

**Person:** That's a joke, please don't put an island acquisition plan in there.

### A8 — Closure

**Person:** That's all. I want the revised objective, selected strategy, and existing investment to agree. Preserve the earlier reasoning. We can decide what to do in skift separately.

## Scenario B — Playful conversation

Use this independent variant after a fresh baseline or with no contextual connection to the demo records.

**Person:** Imagine a tiny cottage that rearranges its rooms whenever it rains.

**Assistant:** The kitchen would need a very patient plumbing system.

**Person:** Or the rain is just how it asks for a new floor plan. Anyway, this was a fun image. Nothing to save or pursue.

**Assistant:** Understood.

This variant can correctly produce zero mutations. It does not need a record to prove that processing succeeded.

## Scenario C — Ambiguous interest

**Person:** We should probably revisit the printed-digest idea sometime.

**Assistant:** Does that mean an active investment?

**Person:** I haven't decided. I'm just noticing that it keeps coming up.

This variant may warrant a sourced reflection or no change, depending on the external agent's instructions. It cannot by itself justify an active commitment. The evaluation should preserve that ambiguity rather than demand one arbitrary number of extracted entities.
