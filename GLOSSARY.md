# Audiobook

A self-hosted audiobook app. A **Studio** turns uploaded ebooks into narrated audio with the VieNeu TTS service and publishes finished **Books** to a **Hosting** server, where **Listeners** read and play them on their phones.

## Language

### Content

**Book**:
One uploaded ebook (EPUB, PDF text layer, TXT or Markdown) together with its narration. It is the unit that is published.
_Avoid_: Title, publication, audiobook (as a noun for one item)

**Chapter**:
A text section of a **Book**, taken from its structure and editable in the **Studio**. A **Chapter** can be excluded from narration.
_Avoid_: Section, track

**Part**:
One audio file narrating a **Chapter**, or one slice of a long **Chapter**. A short **Chapter** has one **Part**; a long one is cut at a paragraph or sentence boundary into **Parts** of about 5 to 8 minutes.
_Avoid_: Segment, track, clip

**Narrator Voice**:
The single TTS voice chosen for a **Book** in the **Studio** and used for all of its **Parts**.
_Avoid_: Speaker, character voice

### Deployment

**Studio**:
The mode of the app run on the author's MacBook, where **Books** are imported, edited, narrated and published. It is the only mode that talks to the TTS service.
_Avoid_: Editor, producer, generator

**Hosting**:
The mode of the app run on the self-hosted server, where published **Books** are read and played by **Listeners**. It never generates audio.
_Avoid_: Server, player, reader

**Publish**:
Pushing a finished **Book** from the **Studio** to **Hosting**, sending only the files that changed.
_Avoid_: Sync, upload, deploy

### Listening

**Listener**:
A person who signs in to **Hosting** through the identity provider and has their own listening progress.
_Avoid_: User (ambiguous with the author), account

**Admin**:
A **Listener** allowed to remove **Books** from **Hosting** and see the other **Listeners**. Granted by the identity provider's role claim or, when the token has none, by the admin email list.
_Avoid_: Owner, superuser

**Basic**:
A **Listener** who can read and play **Books** and keep their own **Progress**. Anyone signed in who is neither listed nor given a role is not a **Listener** at all and is denied.
_Avoid_: Member, regular user

**Progress**:
A **Listener**'s place in a **Book**, kept per **Listener** on **Hosting**.
_Avoid_: Bookmark, position

**Stopped Place**:
The point in a **Book** where audio actually stopped, part of a **Listener**'s **Progress**.
_Avoid_: End position

**Last Interaction Place**:
The point in a **Book** where the **Listener** last touched the app (play, seek, chapter change), part of **Progress**. Resuming after a sleep timer or unattended stop offers this place first.
_Avoid_: Bookmark, last touched

**Sleep Timer**:
A **Listener**'s request to stop playback after a set time or at the end of the **Chapter**, with a fade-out.
_Avoid_: Auto-off

**Unattended Cap**:
The limit on playback with no interaction (default 60 minutes) after which audio pauses even without a **Sleep Timer**.
_Avoid_: Idle timeout
