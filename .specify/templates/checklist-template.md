# Requirements Quality Checklist: [FEATURE NAME]

**Purpose**: Validate specification completeness and clarity before implementation  
**Feature**: [spec.md](./spec.md)

## Content Quality
- [ ] CHK001 Spec focuses on what & why (user behavior, constraints) without premature implementation details
- [ ] CHK002 Every user story has clear, testable Given/When/Then acceptance scenarios
- [ ] CHK003 Edge cases (network/AI failure, missing files, invalid paths, concurrency) are explicitly addressed

## Audiobook Constitution Alignment
- [ ] CHK004 Backward compatibility with existing `workdir/dubber.db` and `config.json` is preserved
- [ ] CHK005 Security & filesystem confinement (`allowed_fs_roots`, no leaked secrets) are respected
- [ ] CHK006 i18n requirements (`en` / `vi` via Lingui) are noted for any UI changes
- [ ] CHK007 Verification & >= 80% test coverage criteria are defined
