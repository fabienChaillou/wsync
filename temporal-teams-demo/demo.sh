#!/usr/bin/env bash
# Scénario de démo : à lancer une fois Temporal, les workers et l'API démarrés.
set -u
API=${API:-http://localhost:8080}

call() { echo; echo "\$ $*"; "$@"; echo; }

echo "=== 1. team-a et team-b démarrent un déploiement avec le MÊME id ==="
call curl -s -X POST "$API/v2/deployments" -H 'X-API-Key: key-a' \
  -d '{"id":"deploy-prod","env":"prod","version":"1.0.0"}'
call curl -s -X POST "$API/v2/deployments" -H 'X-API-Key: key-b' \
  -d '{"id":"deploy-prod","env":"prod","version":"2.0.0"}'

echo "=== 2. team-c part sur la task queue 'heavy' ==="
call curl -s -X POST "$API/v2/deployments" -H 'X-API-Key: key-c' \
  -d '{"id":"deploy-prod","env":"prod","version":"3.0.0"}'

sleep 3

echo "=== 3. Doublon refusé (409) ==="
call curl -s -X POST "$API/v2/deployments" -H 'X-API-Key: key-a' \
  -d '{"id":"deploy-prod","env":"prod","version":"1.0.0"}'

echo "=== 4. Chaque équipe ne voit que ses workflows ==="
call curl -s "$API/v2/deployments" -H 'X-API-Key: key-a'
call curl -s "$API/v2/deployments" -H 'X-API-Key: key-b'

echo "=== 5. Statut (query) : en attente d'approbation ==="
call curl -s "$API/v2/deployments/deploy-prod" -H 'X-API-Key: key-a'

echo "=== 6. team-a approuve, team-b refuse ==="
call curl -s -X POST "$API/v2/deployments/deploy-prod/approve" -H 'X-API-Key: key-a' -d '{"approved":true}'
call curl -s -X POST "$API/v2/deployments/deploy-prod/approve" -H 'X-API-Key: key-b' -d '{"approved":false}'

echo "=== 7. Workflow inconnu ou d'une autre équipe : 404 ==="
call curl -s "$API/v2/deployments/n-existe-pas" -H 'X-API-Key: key-a'

sleep 7
echo "=== 8. Résultats finaux ==="
call curl -s "$API/v2/deployments/deploy-prod" -H 'X-API-Key: key-a'
call curl -s "$API/v2/deployments/deploy-prod" -H 'X-API-Key: key-b'

echo "=== 9. Rate limit team-a (1 req/s, burst 3) : des 429 attendus ==="
for i in $(seq 1 6); do
  curl -s -o /dev/null -w "requête $i -> HTTP %{http_code}\n" "$API/v2/deployments" -H 'X-API-Key: key-a'
done

echo
echo "UI : http://localhost:8233/namespaces/workflows/workflows?query=Team%3D%22team-a%22"
