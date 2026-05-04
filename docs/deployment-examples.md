# Deployment Examples

These examples show the minimum runtime hardening expected when deploying the
template in containerized environments.

## Non-Kubernetes Container Example

```sh
docker run --rm \
  -p 8080:8080 \
  --read-only \
  --cap-drop=ALL \
  --security-opt=no-new-privileges \
  --tmpfs /tmp:rw,noexec,nosuid,size=16m \
  -e APP_ENV=production \
  -e PORT=8080 \
  -e DATABASE_URL='postgres://user:pass@db.example.internal/demo-go-app?sslmode=verify-full' \
  -e SESSION_SECRET='replace-with-a-real-secret' \
  demo-go-app:latest
```

Notes:

- Publish only the app port unless there is a documented reason to expose the
  management listener.
- Keep the root filesystem read-only and add only narrowly scoped writable
  mounts such as `/tmp` when the runtime genuinely needs them.
- Drop all Linux capabilities unless a specific runtime feature proves one is
  required.

## Kubernetes Example

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-go-app
spec:
  replicas: 2
  selector:
    matchLabels:
      app: demo-go-app
  template:
    metadata:
      labels:
        app: demo-go-app
    spec:
      containers:
        - name: app
          image: demo-go-app:latest
          ports:
            - containerPort: 8080
          env:
            - name: APP_ENV
              value: production
            - name: PORT
              value: "8080"
            - name: DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: demo-go-app
                  key: database-url
            - name: SESSION_SECRET
              valueFrom:
                secretKeyRef:
                  name: demo-go-app
                  key: session-secret
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop:
                - ALL
            readOnlyRootFilesystem: true
            runAsNonRoot: true
          volumeMounts:
            - name: tmp
              mountPath: /tmp
          resources:
            requests:
              cpu: 100m
              memory: 128Mi
            limits:
              cpu: 500m
              memory: 512Mi
      volumes:
        - name: tmp
          emptyDir: {}
```

Operational notes:

- Keep the management listener cluster-internal unless you add explicit auth and
  a clear operator access path.
- Use a `Service` or `Ingress` only for the app listener.
- Preserve termination grace periods long enough for the existing five-second
  shutdown path to drain traffic.
