#!/bin/sh
docker tag ghcr.io/marcobeierer/amphibienzaun-app:latest ghcr.io/marcobeierer/amphibienzaun-app:stable
docker push ghcr.io/marcobeierer/amphibienzaun-app:stable

echo ""
echo "don't forget to create a release tag"
