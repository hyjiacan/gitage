# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Gitage is a static web server based on Git that automatically deploys web content from Git repositories when webhooks are received. It's designed to work with platforms like Gitea, Gogs, GitLab, and GitHub.

The application serves static content from Git repositories, with special support for Markdown documentation sites. When a webhook is received, it checks out the repository, processes the content according to configuration, and makes it available via HTTP.

## Key Features

1. **Git Integration**: Automatically checks out repositories via webhooks
2. **Static File Serving**: Serves static web content from Git repositories
3. **Markdown Support**: Special rendering for Markdown documentation with navigation sidebar
4. **Multiple Repository Support**: Organizes content by user/project/branch structure
5. **File Explorer**: Provides directory browsing with file metadata
6. **Document Processing**: Converts Word documents, Excel files, and other formats to HTML

## Architecture Overview

### Core Components

1. **HTTP Server** (`app/server.js`): Node.js HTTP server that handles all requests
2. **Routing System** (`app/router.js`): Custom router with dynamic parameter support
3. **Git Integration** (`app/misc/deploy.js`): Handles repository checkout and deployment
4. **Webhook Handler** (`app/routes/hook.js`): Processes Git webhooks from various platforms
5. **Project Serving** (`app/routes/project.js`): Serves project content with special handling for Markdown
6. **Template Engine**: Custom template system for HTML rendering

### Directory Structure

- `app/`: Main application code
  - `routes/`: Route handlers for different URL patterns
  - `http-handlers/`: Special handlers for document formats (Word, Excel, etc.)
  - `misc/`: Utility modules (logging, caching, deployment)
  - `libs/`: Embedded libraries (mammoth for Word processing)
- `web/`: Static assets and templates
  - `templates/`: HTML templates with custom template syntax
  - `static/`: CSS, JavaScript, and other static assets
- `dist/`: Built application output
- `projects/`: Deployed project content (runtime directory)
- `repos/`: Temporary repository checkouts (runtime directory)

## Development Commands

### Building
```bash
npm run build
```
Packages the application into the `dist/` directory using Webpack.

### Development Mode
```bash
npm run dev
```
Runs the application in development mode with auto-restart on file changes.

### Production Mode
```bash
npm run serve
```
Runs the built application from the `dist/` directory.

## Configuration

### Server Configuration
Create a `config` file in the root directory:
```
DEBUG = false
HOST = 0.0.0.0
PORT = 1997
LOG_PATH = logs
PROJECT_ROOT_PATH = projects
LOG_LEVEL = info
PROJECT_CHECKOUT_PATH =
```

### Repository Configuration
Each repository should include a `gitage.config.json` file:
```json
{
  "type": "markdown",
  "path": "docs",
  "index": "index.html",
  "tag": true,
  "branch": "master",
  "ignore": ["file", "dir", "..."]
}
```

## Key Routes

- `/` - Homepage showing recent projects
- `/projects/` - List of all projects
- `/projects/:user/:project/:branch/` - Project content serving
- `/raw/:user/:project/:branch/*` - Raw file serving
- `/hook/` - Git webhook endpoint

## Deployment Workflow

1. Webhook received at `/hook/`
2. Repository is checked out to temporary location
3. Content is processed and copied to project directory
4. Files are served via HTTP routes
5. Cache is invalidated for affected content

## Important Notes

- The application uses synchronous file operations extensively
- Git operations are performed via command line execution
- Template engine uses custom syntax with `<t-*>` tags
- File metadata can be retrieved from Git history (optional)
- Cross-platform support for file copying (Windows/Linux)