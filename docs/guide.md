# Composition Factory Guide

Welcome to Composition Factory — the visual canvas and schema-aware generator for Crossplane v2 Compositions and CompositeResourceDefinitions (XRDs).

---

## 1. The Composition Loop

1. **Discover & Add Sources**: Use the **Sources** rail or **Catalogue** to add provider packages (e.g. AWS RDS, SQS, IAM) or scan live cluster CRDs.
2. **Compose Kinds**: Drag kinds from the **Kinds** palette onto the canvas. Every field validates against the real OpenAPI schema from the provider CRD.
3. **Wire Parameters & Status**: Drag parameter dots directly onto resource cards to bind inputs (`params.<name>`), or drag output status ports onto target fields/annotations (`resources.<name>.status.atProvider.<field>`).
4. **Inspect & Refine**: Select any resource or the XRD composite card to customize fields, envelopes (`providerConfigRef`, `writeConnectionSecretToRef`), pipeline steps, or flow control (`when`, `forEach`).
5. **Live Generation**: The **Generated** drawer continuously generates byte-deterministic `composition.yaml`, `definition.yaml`, and `functions.yaml`.

---

## 2. Wire & Port System

| Wire Type | Color | Description |
| :--- | :--- | :--- |
| **XRD Spec** | Blue (`--wire-xrd`) | Connects an XRD parameter to a resource input field (`from: params.X`). |
| **Shared** | Olive (`--shared`) | Connects a single parameter feeding multiple resource fields across cards. |
| **Status Wire** | Teal (`--wire-status`) | Connects an observed status output from one resource into a dependent field or annotation (`from: resources.A.status.atProvider.X`). |
| **Native Ref** | Rust (`--wire-ref`) | References between native Kubernetes objects. |

---

## 3. Keyboard & Gesture Shortcuts

- **Copy / Duplicate**: `⌘C` / `Ctrl+C` on a selected resource card to copy; `⌘V` / `Ctrl+V` to paste a duplicate with distinct naming and preserved wiring.
- **Delete**: `Delete` / `Backspace` on a selected card removes the resource (prompts confirmation if active wires would drop).
- **Zoom**: Mouse wheel zooms centered at the cursor; `+` and `-` controls in the bottom-right bar.
- **Pan**: `Shift + Scroll` or click-and-drag the empty canvas ground.
- **Reset View**: `⌂` button resets zoom to 100% and returns the canvas origin to (0, 0).
- **Undo / Redo**: `⌘Z` / `Ctrl+Z` to undo; `⇧⌘Z` / `Shift+Ctrl+Z` to redo.

---

## 4. Starter Blueprints

Composition Factory includes curated starter blueprints accessible via the **Examples** topbar button or the **Guide** tab:

- ⚡ **AWS IRSA (IAM Role + EKS ServiceAccount)**: Production-ready IAM Role with scoped AssumeRole trust policy, S3 permissions policy, and native K8s ServiceAccount with role-arn status annotation wire.
- 🗄️ **AWS RDS PostgreSQL Database**: Production-grade RDS PostgreSQL instance with storage autoscaling, backup retention, engine versioning, deletion protection, and credentials connection secret envelope.
- 📦 **Full-Stack Microservice (App + SQS + IRSA + RDS)**: Full-stack microservice composition combining native K8s Deployment & Service with an AWS SQS queue, IAM IRSA ServiceAccount, and AWS RDS PostgreSQL database.
- 🌐 **Cloud-Agnostic Web Workload**: Zero-dependency cloud-agnostic application composing native Kubernetes Deployment, Service, ConfigMap, and ServiceAccount with full environment & port wiring.
- ⏱️ **Cloud-Agnostic Scheduled CronJob**: Periodic batch task orchestration composing native Kubernetes CronJob, ConfigMap, and ServiceAccount with cron scheduling and concurrency policies.
- 🪣 **AWS S3 Secure Storage Bucket**: Secure AWS S3 Bucket with server-side encryption, versioning configuration, and strict public access block controls.
- 📬 **AWS SQS Queue with Dead Letter Queue**: Resilient AWS SQS messaging topology with Main Queue, Dead Letter Queue (DLQ), and Queue Policy status wire.
- ☁️ **Google Cloud Storage Bucket**: Production-ready Google Cloud Storage bucket with configurable location, storage class, and object versioning.
- 🐘 **Azure Flexible Server PostgreSQL**: Production-ready Azure Database for PostgreSQL Flexible Server with compute sizing, storage allocation, and integrated firewall rule.
- 🧩 **Cloud-Agnostic Portable Database**: Zero-dependency portable database abstraction composing an in-cluster PostgreSQL StatefulSet, Service, and credentials Secret.
- 🔐 **External Secrets Operator Integration**: Kubernetes secret synchronization topology integrating External Secrets Operator with vault backends via SecretStore and ExternalSecret annotations.

---

## 5. Live Render Validation

Click **Validate** in the topbar to execute a real `crossplane composition render` against an XR synthesized from your XRD. The status chip reports the composed resource count or exact Crossplane engine validation errors.

---

## 6. The Inspector: Essentials, Manifest and Fields

Selecting a resource card opens it in the inspector.

- **Essentials** sit on top: the handful of typed rows that make the kind work (a Deployment's app label, image, replicas and container port; a Service's target app; a Queue's region), each taking a literal, a wire or a raw template. A row that names a parameter has an **expose** button: it declares an XRD parameter with the current value as its default and wires the field to it. Workloads get an environment-variable repeater whose values can be literals or wires.
- **Manifest** (the default view below the essentials) shows the resource's `fields` as nested, manifest-shaped YAML — a native kind as the object it composes, a managed resource as its `spec.forProvider` — with the blueprint's own `{from: …}` / `{raw: …}` wrappers at the leaves (grammar in [dsl.md](dsl.md#manifest-view-of-a-resource)). **edit** swaps the view for a textarea; **Apply** (`⌘⏎`) sends the YAML through the same schema gate as the field routes, so an unknown key, a scalar at an object position or a value of the wrong type is refused with the offending line named and selected, and the editor stays open. **Cancel** (`Esc`) discards. The dropdown inserts a parameter or sibling-status wire at the cursor. A change made elsewhere while the editor is open re-renders the pane but keeps what you typed.
- **Fields** restores the full schema list with its Required / Set / All segment.
- **Search** (the box under the pane header) matches field paths and descriptions. In the Fields view it filters the list and, while a query is active, searches every schema leaf regardless of the Required / Set / All choice; in the Manifest view it lists the matching schema fields under the manifest, and clicking one opens the Fields view on it. The view choice persists across reloads.
