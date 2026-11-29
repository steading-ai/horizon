# Research rationale

Research informed the questions horizon needs to handle; it did not validate this exact domain model or interface. The citations below are the sources that shaped each design choice.

This document connects that research to design choices. The [vision](vision.md) fixes the scope; the model is a set of coherent, testable defaults within it.

## Recover orientation rather than maximize captured information

Distributed cognition offers a perspective on thinking across a person, representations, tools, and coordinated activity. It does not establish that adding an external memory or more agents improves reasoning. For horizon, it suggests evaluating the whole working arrangement: can the user recover context, choose direction, and act with less total effort? [Hollan, Hutchins, and Kirsh, 2000](https://doi.org/10.1145/353485.353487).

This motivates direct context retrieval and views of current direction. It also motivates counting maintenance, correction, and reading costs. A greater number of records is not a success measure.

Keeping, finding, remembering to return, and recovering relevance should remain distinguishable. An early personal-information study observed how saving a link in an attended place could preserve a reminder and a reason for its usefulness. The small study does not establish a modern product design, but the distinction is valuable. [Jones, Bruce, and Dumais, 2001](https://www.microsoft.com/en-us/research/wp-content/uploads/2016/08/CIKM-paper-camera-ready-1.pdf).

horizon therefore retains sources and reasoning, but its first version does not add automatic resurfacing. Return context is assembled on request. Whether proactive resurfacing would earn its interruption cost is a later question.

## Structure has a cost even when agents produce it

Shipman and Marshall examine problems with formalizing intellectual work, including tacit knowledge, overhead, premature categories, and context-dependent meaning. Their reflective analysis also notes the burden of confirming machine-inferred structure. It is not a general result against structured tools. [Shipman and Marshall, 1999](https://doi.org/10.1023/A:1008716330212).

horizon uses explicit types where operations differ, while allowing prose, optional memberships, minimal capture, and later reorganization. It does not require every source passage to be decomposed into records or a universal set of thinking modes.

The exact six-kind vocabulary remains a hypothesis. It earns its place if people and agents can perform useful operations more reliably than with undifferentiated text. If two kinds consistently have the same useful behavior, their distinction should be revisited.

## Exploration can revise the desired end

A study of nine experienced industrial designers examined how problem formulations and candidate solutions develop together. It supplies a bounded example of goals and approaches co-evolving, not a universal model of all thought. [Dorst and Cross, 2001](https://doi.org/10.1016/S0142-694X(01)00009-6).

This supports preserving inquiry and possibility independently from outcomes. It also supports revision history when an outcome changes. An exploration that changes the goal should remain intelligible; the system should not misrepresent every change as failure or every detour as progress.

Effectuation theory distinguishes selecting means for a fixed result from considering possible results with available means. Its original propositions do not establish a generally superior strategy. [Sarasvathy, 2001](https://doi.org/10.5465/amr.2001.4378020).

horizon can represent either process because it stores the results rather than executing a prescribed planning method. horizon also requires serious, goal-oriented achievement, so exploration does not replace success criteria, strategy selection, or deliberate investment.

## Pausing and returning need less than a complete speculative plan

Laboratory planning research found both reduced cognitive interference from unfinished goals and, in a later study, cases where specific plans impaired recognition of a useful alternative route. These narrow findings justify examining detail and flexibility together; they do not prove that a particular return-note format will help a long-term project. [Masicampo and Baumeister, 2011](https://doi.org/10.1037/a0024192); [2012](https://doi.org/10.1521/soco.2012.30.1.37).

horizon allows a paused inquiry or investment to retain its current question, decision, evidence, and source links. It does not require users to decompose all future work before they can stop. The acceptance scenario asks whether the stored information is enough to understand the thread again.

## Separate long-term direction from one forecast

Adaptive planning methods examine possible paths, assumptions, signposts, and conditions for changing course. Their published water-management setting relies on objectives and models different from personal work. The transferable insight is a set of planning questions, not a requirement to reproduce the method. [Haasnoot and colleagues, 2013](https://doi.org/10.1016/j.gloenvcha.2012.12.006).

horizon stores strategy assumptions and review conditions alongside optional dates and horizons. It does not impose fixed quarters, probability estimates, a universal roadmap hierarchy, or a forecasting engine. Agents may provide sourced analyses, and people can revise direction in response.

## Account for the effort of choice

Exploration–exploitation models describe tradeoffs between learning processes with different feedback and time horizons. They do not provide an optimal percentage to spend on each activity. [March, 1991](https://doi.org/10.1287/orsc.2.1.71).

horizon permits commitments to exploration as well as delivery, with declared resources in several dimensions. It does not automatically optimize those allocations or infer that a person's attention is the bottleneck. Actual use should distinguish token scarcity, review burden, missing context, and competing values.

Value-of-information analysis distinguishes acquiring more information from improving a consequential choice. Costs and delay matter when deciding whether to acquire it. This is a decision-analytic method, not evidence for a particular personal dashboard. [Canessa and colleagues, 2015](https://doi.org/10.1111/2041-210X.12423).

The product supports recording an inquiry's purpose and a commitment's scope. The agent or person decides how much investigation is worthwhile. Curiosity and enjoyment can be ends themselves; they do not need to be justified as future productivity.

## Preserve authority and evaluate more than a persuasive explanation

Human-automation research distinguishes acquiring information, analyzing it, selecting a choice, and implementing a choice. This helps separate an agent's interpretation from a resource commitment or an action in another system. [Parasuraman, Sheridan, and Wickens, 2000](https://doi.org/10.1109/3468.844354).

horizon records attributed decisions, source evidence, and the authenticated writer separately. It does not manufacture verified endorsement from a transcript, and it does not ask for human confirmation on every provisional association. The external agent operates within its established authority.

A meta-analysis of 106 experiments found heterogeneous outcomes from combining humans and AI. The reviewed studies were published between 2020 and June 2023 and do not estimate current coding-agent capability. Its useful lesson here is to evaluate performance and understanding separately from a general assumption of synergy. [Vaccaro, Almaatouq, and Malone, 2024](https://doi.org/10.1038/s41562-024-02024-1).

A coherent overview can still omit important possibilities or overstate commitment. The trial should therefore examine accuracy, recovered understanding, current choice, and total effort as well as whether the interface feels helpful.

## Hypotheses deliberately exposed by the first version

| Design default | Why try it | What would make it worth revisiting |
|---|---|---|
| Achievement and maintenance outcomes | Distinguish a result from a standing condition without another entity family. | Responsibilities repeatedly need different behavior or become awkward outcomes. |
| Optional ambition/goal/objective scale | Preserve familiar distinctions while avoiding mandatory hierarchy. | Users ignore the distinction or use it inconsistently without benefit. |
| Multiple area memberships | Allow cross-cutting work without copies. | Membership and scope rules create more confusion than navigation value. |
| Scoped planning placement | Let the same outcome have different prominence in different contexts. | Users cannot predict which arrangement they are editing or maintaining. |
| General contributions | Allow several agents to add understanding without rewriting a canonical page. | Important reasoning becomes difficult to recover from accumulated contributions. |
| Declarative allocations | Represent intended investment without duplicating execution accounting. | Users need a different resource model to make actual choices. |
| Deterministic return context | Make orientation available without inference. | Stored fields and history are insufficient without additional synthesis. |

These are observations for a complete real-use trial. They are not reasons to replace the requested product with an isolated mockup. Build the agreed scope, make the choices legible, and let use provide the next evidence.
