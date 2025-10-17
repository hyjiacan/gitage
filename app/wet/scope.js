const scope = {
  merge(data, parentScope) {
    return {
      ...(parentScope || {}),
      data
    }
  }
}

module.exports = scope;
