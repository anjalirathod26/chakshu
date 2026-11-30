# Git Conventions Rule

1. **Commit Message Format:**
   Follow Conventional Commits specification:
   `<type>(<scope>): <short imperative summary>`

   - `feat`: A new feature or capability
   - `fix`: A bug fix
   - `docs`: Documentation updates
   - `test`: Adding or correcting tests
   - `refactor`: Code reorganization without behavioral change
   - `chore`: Tooling, build system, or dependency updates

2. **Branch Naming:**
   - `feat/<feature-name>`
   - `fix/<issue-name>`
   - `docs/<doc-topic>`

3. **Clean Worktree:**
   - Keep working directory clean.
   - Do not stage `.env`, local binaries, or test databases.
