const scope = {
  merge(data, parentScope) {
    // If data is an object, merge its properties into the scope
    if (data && typeof data === 'object' && !Array.isArray(data)) {
      return Object.assign({}, parentScope || {}, data);
    }
    // Otherwise, just return the parent scope
    return parentScope || {};
  }
}

module.exports = scope;
