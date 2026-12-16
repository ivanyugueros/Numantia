"""Example WSGI plugin. Run behind a TLS proxy, e.g. gunicorn examples.plugin:app."""
import hmac
import json
import os

def app(environ, start_response):
    def respond(status, body):
        start_response(status, [('Content-Type', 'application/json')])
        return [json.dumps(body).encode()]
    token = os.environ.get('PLUGIN_TOKEN')
    if not token or not hmac.compare_digest(environ.get('HTTP_AUTHORIZATION', ''), 'Bearer '+token):
        return respond('401 Unauthorized', {})
    size = int(environ.get('CONTENT_LENGTH') or 0)
    if environ['REQUEST_METHOD'] != 'POST' or not 0 < size <= 8 * 1024 * 1024:
        return respond('400 Bad Request', {})
    data = json.loads(environ['wsgi.input'].read(size))
    if data['apiVersion'] != 'v1':
        return respond('400 Bad Request', {})
    migration = any(f['Filename'].startswith('db/migrations/') for f in data['files'])
    return respond('200 OK', {'verdict':'flag' if migration else 'pass',
                              'reason':'Review database migration' if migration else 'No migration changes'})
